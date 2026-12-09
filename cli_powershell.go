package main

// Lógica do upgrade do WINDOWS. Fica sem build tag de propósito: é só montagem
// de string, e assim o CI (que roda os testes no Linux) cobre a proteção
// contra injeção. Quem executa o comando é cli_windows.go.

import (
	"errors"
	"fmt"
	"strings"
)

const upgradeScriptURL = "https://github.com/andre-valadares/deskpilot-agent/releases/latest/download/install.ps1"

// buildUpgradeScript monta o mesmo comando do dashboard a partir da config
// atual, para a atualização não depender de acessar o dashboard.
func buildUpgradeScript(cfg *Config) (string, error) {
	if cfg.Token == "" || cfg.ApiURL == "" {
		return "", errors.New("config sem token ou API — reinstale pelo comando do dashboard")
	}
	// Valores entram entre aspas simples no PowerShell: recusa aspas simples
	// para não permitir injeção de comando via config adulterada.
	if strings.ContainsRune(cfg.Token, '\'') || strings.ContainsRune(cfg.ApiURL, '\'') {
		return "", errors.New("config inválida (aspas no token ou na API) — reinstale pelo comando do dashboard")
	}
	s := fmt.Sprintf("& ([scriptblock]::Create((irm %s))) -Token '%s' -Api '%s'", upgradeScriptURL, cfg.Token, cfg.ApiURL)
	if cfg.Debug {
		s += " -FileLog"
	}
	return s, nil
}
