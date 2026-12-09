package main

// Subcomandos de manutenção: `deskpilot-agent <comando>`. Sem subcomando
// (como o serviço é iniciado), o binário roda o agente normalmente.
//
// Organização — uma "caixinha" por sistema:
//   cli.go          comum: roteamento, ajuda, status/debug, utilitários
//   cli_windows.go  Windows: elevação, serviço (SCM), upgrade via PowerShell
//   cli_linux.go    Linux:   ainda não implementado (systemd)
//   cli_darwin.go   macOS:   ainda não implementado (launchd)
//   cli_log.go      comando log (só lê arquivo — igual em todo sistema)
//   cli_powershell.go  monta o comando de upgrade do Windows; sem build tag
//                      de propósito, para o CI (Linux) testar essa lógica
//
// Cada arquivo de sistema implementa:
//   cliPreflight() error                  privilégios ok? (recusa antes de agir)
//   serviceState() (string, error)        estado do serviço, legível
//   restartService() error                para e inicia o serviço
//   upgradeAgent(*Config, io.Writer) error reinstala a última versão

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const cliUsage = `Uso: deskpilot-agent <comando>

Comandos:
  status         versão, estado do serviço e configuração (token mascarado)
  restart        reinicia o serviço
  debug on|off   liga/desliga o log em arquivo e reinicia o serviço
  upgrade        reinstala a versão mais recente mantendo token, API e debug
  log [-n N] [-f]  últimas N linhas do log (padrão 30); -f acompanha ao vivo
  version        mostra a versão

Exceto version/help, os comandos exigem privilégios de administrador.
`

// isCLICommand: o primeiro argumento é um subcomando (não uma flag como --install).
func isCLICommand(args []string) bool {
	return len(args) > 0 && !strings.HasPrefix(args[0], "-")
}

func runCLI(args []string, stdout, stderr io.Writer) int {
	cmd := args[0]
	switch cmd {
	case "version":
		fmt.Fprintln(stdout, version)
		return 0
	case "help":
		fmt.Fprint(stdout, cliUsage)
		return 0
	case "status", "restart", "debug", "upgrade", "log":
	default:
		fmt.Fprintf(stderr, "comando desconhecido: %q\n\n%s", cmd, cliUsage)
		return 2
	}

	// Checa privilégios ANTES de qualquer ação: sem eles, não executa nada.
	if err := cliPreflight(); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	var err error
	switch cmd {
	case "status":
		err = cliStatus(stdout)
	case "restart":
		if err = restartService(); err == nil {
			fmt.Fprintln(stdout, "serviço reiniciado")
		}
	case "debug":
		err = cliDebug(args[1:], stdout)
	case "upgrade":
		err = cliUpgrade(stdout)
	case "log":
		err = cliLog(args[1:], stdout)
	}
	if err != nil {
		fmt.Fprintln(stderr, "erro:", err)
		return 1
	}
	return 0
}

func cliLoadConfig() (*Config, error) {
	cfg, err := LoadConfig()
	if err != nil {
		return nil, fmt.Errorf("config não encontrada em %s: %w", configPath(), err)
	}
	return cfg, nil
}

func cliStatus(w io.Writer) error {
	cfg, err := cliLoadConfig()
	if err != nil {
		return err
	}
	state, err := serviceState()
	if err != nil {
		state = fmt.Sprintf("indisponível (%v)", err)
	}
	fmt.Fprintf(w, "versão:  %s\n", version)
	fmt.Fprintf(w, "serviço: %s\n", state)
	fmt.Fprintf(w, "api:     %s\n", cfg.ApiURL)
	fmt.Fprintf(w, "token:   %s\n", maskToken(cfg.Token))
	fmt.Fprintf(w, "debug:   %v\n", cfg.Debug)
	if cfg.Debug {
		fmt.Fprintf(w, "log:     %s\n", logPath())
	}
	return nil
}

func cliDebug(args []string, w io.Writer) error {
	if len(args) != 1 {
		return errors.New("uso: deskpilot-agent debug on|off")
	}
	on, err := parseOnOff(args[0])
	if err != nil {
		return err
	}
	cfg, err := cliLoadConfig()
	if err != nil {
		return err
	}
	if cfg.Debug == on {
		fmt.Fprintf(w, "debug já está %s — nada a fazer\n", args[0])
		return nil
	}
	cfg.Debug = on
	if err := SaveConfig(cfg); err != nil {
		return fmt.Errorf("salvar config: %w", err)
	}
	if err := restartService(); err != nil {
		return fmt.Errorf("config salva, mas o serviço não reiniciou: %w", err)
	}
	fmt.Fprintf(w, "debug %s — serviço reiniciado\n", args[0])
	return nil
}

func cliUpgrade(w io.Writer) error {
	cfg, err := cliLoadConfig()
	if err != nil {
		return err
	}
	return upgradeAgent(cfg, w)
}

func parseOnOff(v string) (bool, error) {
	switch strings.ToLower(v) {
	case "on", "true":
		return true, nil
	case "off", "false":
		return false, nil
	}
	return false, fmt.Errorf("valor inválido %q — use on ou off", v)
}

// maskToken mostra só o início e o fim, o suficiente para conferir qual é.
func maskToken(t string) string {
	if len(t) <= 8 {
		return "****"
	}
	return t[:4] + "…" + t[len(t)-4:]
}

// exitCLI isola o os.Exit para o main.
func exitCLI(args []string) {
	os.Exit(runCLI(args, os.Stdout, os.Stderr))
}
