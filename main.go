package main

import (
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
)

// version é preenchida no build do release pelo goreleaser (-X main.version=<tag>).
// Builds locais (go build) ficam com "dev".
var version = "dev"

func main() {
	// Subcomandos de manutenção (restart, debug, upgrade...). O serviço é
	// iniciado sem argumentos, então nunca cai aqui.
	if isCLICommand(os.Args[1:]) {
		exitCLI(os.Args[1:])
	}

	token := flag.String("token", "", "agent token")
	apiURL := flag.String("api", "", "DeskPilot API URL (e.g. https://wol.deskpilot.xyz)")
	install := flag.Bool("install", false, "save config and register as system service")
	debug := flag.Bool("debug", false, "enable file logging (persisted in config)")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return
	}

	if *install {
		if *token == "" || *apiURL == "" {
			log.Fatal("--token e --api são obrigatórios para --install")
		}
		cfg := &Config{Token: *token, ApiURL: strings.TrimRight(*apiURL, "/"), Debug: *debug}
		if err := SaveConfig(cfg); err != nil {
			log.Fatalf("erro ao salvar config: %v", err)
		}
		// O instalador (install.ps1/install.sh) chama --install só para gravar a
		// config e registra o serviço logo em seguida — nada a pedir ao usuário.
		fmt.Println("Config salva em", configPath())
		return
	}

	cfg, err := LoadConfig()
	if err != nil {
		log.Fatalf("config não encontrada — rode com --token e --api --install primeiro: %v", err)
	}

	if cfg.Debug {
		setupFileLogging()
	}

	log.Printf("deskpilot-agent %s iniciado", version)
	log.Printf("config carregada: api=%s debug=%v", cfg.ApiURL, cfg.Debug)

	a := &agent{cfg: cfg}

	// Windows: rodando como serviço, o SCM avisa antes do desligamento
	// (PRESHUTDOWN) — único jeito documentado de reportar OFF ao desligar na mão.
	if runAsService(a) {
		return
	}

	// Linux/macOS (systemd/launchd enviam SIGTERM) e execução manual no console
	go a.handleSignals()
	a.run()
}

// agent concentra o estado compartilhado entre listener, heartbeat, TurnOff
// e os avisos de desligamento do sistema.
type agent struct {
	cfg *Config
	// true a partir do início do desligamento: pausa o heartbeat para que um
	// ON atrasado nunca sobrescreva o OFF já reportado.
	shuttingDown atomic.Bool
}

// run inicia heartbeat, refresh de MACs e listener WoL. Bloqueia.
func (a *agent) run() {
	initialMACs, err := ownMACAddresses()
	if err != nil {
		log.Fatalf("erro ao obter MACs locais: %v", err)
	}
	log.Printf("MACs monitorados: %v", initialMACs)
	macs := &macSet{}
	macs.Set(initialMACs)
	go refreshMACs(macs)

	hb := newHeartbeat(func() error { return reportState(a.cfg, "ON") }, &a.shuttingDown)
	startErr := reportState(a.cfg, "ON")
	hb.scheduleAfter(startErr)
	if startErr != nil {
		log.Printf("aviso: reportState ON falhou: %v — nova tentativa às %s", startErr, hb.next.Format("15:04:05"))
	} else {
		log.Println("reportState ON: OK")
	}
	go hb.run()

	var processing atomic.Bool
	runWoLListener(macs, func() {
		if !processing.CompareAndSwap(false, true) {
			log.Println("WoL ignorado — processamento já em andamento")
			return
		}
		go func() {
			defer processing.Store(false)
			handleWoL(a.cfg, &a.shuttingDown)
		}()
	})
}

// handleSignals: SIGTERM/SIGINT (desligamento no Linux/macOS, Ctrl+C no console).
func (a *agent) handleSignals() {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT)
	<-sigs
	a.reportOffForShutdown("sinal recebido")
	os.Exit(0)
}

// reportOffForShutdown reporta OFF uma única vez por desligamento, com timeout
// curto para nunca atrasar o desligamento do sistema.
func (a *agent) reportOffForShutdown(reason string) {
	reportOffOnce(&a.shuttingDown, reason, func() error {
		return reportStateWith(shutdownHTTPClient, a.cfg, "OFF")
	})
}

// reportOffOnce: se o desligamento já começou (ex.: o próprio agente executou
// o TurnOff e já reportou OFF), não reporta de novo. Devolve se reportou.
func reportOffOnce(shuttingDown *atomic.Bool, reason string, report func() error) bool {
	if !shuttingDown.CompareAndSwap(false, true) {
		log.Printf("%s — OFF já reportado por este desligamento, ignorando", reason)
		return false
	}
	log.Printf("%s — reportando OFF", reason)
	if err := report(); err != nil {
		log.Printf("reportState OFF no desligamento falhou: %v", err)
	} else {
		log.Println("reportState OFF no desligamento: OK")
	}
	return true
}

func handleWoL(cfg *Config, shuttingDown *atomic.Bool) {
	cmd, err := readCommandWithRetry(cfg)
	if err != nil {
		log.Printf("erro ao ler comando: %v", err)
		return
	}
	log.Printf("pendingCommand: %q", cmd)

	switch cmd {
	case "":
		log.Println("nenhum comando pendente — WoL ignorado")
	case "TurnOff":
		executeTurnOff(func(state string) error { return reportState(cfg, state) }, shutdown, shuttingDown)
	default:
		log.Printf("comando desconhecido %q — ignorado", cmd)
	}
}

// executeTurnOff reporta OFF ANTES de desligar: depois do `shutdown /t 0` a
// rede pode cair a qualquer momento e o reporte se perderia. Se o reporte
// falhar, desliga mesmo assim. Se o shutdown falhar, o PC continua ligado,
// então o estado volta para ON e o heartbeat é retomado.
func executeTurnOff(report func(state string) error, doShutdown func() error, shuttingDown *atomic.Bool) {
	shuttingDown.Store(true)

	if err := report("OFF"); err != nil {
		log.Printf("erro ao reportar OFF (desligando mesmo assim): %v", err)
	} else {
		log.Println("reportState OFF: OK")
	}

	log.Println("executando shutdown...")
	if err := doShutdown(); err != nil {
		log.Printf("erro no shutdown: %v — revertendo estado para ON", err)
		shuttingDown.Store(false)
		if err := report("ON"); err != nil {
			log.Printf("erro ao reverter estado para ON: %v", err)
		}
		return
	}
	log.Println("shutdown iniciado com sucesso")
}

func shutdown() error {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		c = exec.Command(`C:\Windows\System32\shutdown.exe`, "/s", "/t", "0")
	default:
		c = exec.Command("shutdown", "-h", "now")
	}
	out, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w; output: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func logPath() string {
	programData := os.Getenv("ProgramData")
	if programData != "" {
		return filepath.Join(programData, "DeskPilot", "agent.log")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".deskpilot", "agent.log")
}

func setupFileLogging() {
	path := logPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	// Arquivo PRIMEIRO: MultiWriter para no primeiro erro, e como serviço do
	// Windows o Stderr é um handle inválido — com ele na frente, nada chegava
	// ao arquivo (log ficava com 0 bytes).
	log.SetOutput(io.MultiWriter(f, os.Stderr))
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	log.Printf("log iniciado em %s", path)
}

func ownMACAddresses() ([]string, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var macs []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if len(iface.HardwareAddr) == 0 {
			continue
		}
		macs = append(macs, normalizeMACBytes(iface.HardwareAddr))
	}
	return macs, nil
}

func normalizeMACBytes(hw net.HardwareAddr) string {
	return strings.ToUpper(hw.String())
}

// WoL magic packet: 6 bytes 0xFF + 16 repetições do MAC de 6 bytes = 102 bytes
func extractMACFromWoL(pkt []byte) string {
	if len(pkt) < 102 {
		return ""
	}
	for i := 0; i < 6; i++ {
		if pkt[i] != 0xFF {
			return ""
		}
	}
	macBytes := pkt[6:12]
	for rep := 1; rep < 16; rep++ {
		if string(pkt[6+rep*6:12+rep*6]) != string(macBytes) {
			return ""
		}
	}
	return strings.ToUpper(hex.EncodeToString(macBytes[:1]) + ":" +
		hex.EncodeToString(macBytes[1:2]) + ":" +
		hex.EncodeToString(macBytes[2:3]) + ":" +
		hex.EncodeToString(macBytes[3:4]) + ":" +
		hex.EncodeToString(macBytes[4:5]) + ":" +
		hex.EncodeToString(macBytes[5:6]))
}

func containsMAC(macs []string, target string) bool {
	for _, m := range macs {
		if m == target {
			return true
		}
	}
	return false
}
