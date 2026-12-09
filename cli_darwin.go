//go:build darwin

package main

// CLI no macOS: AINDA NÃO IMPLEMENTADO (agente macOS nunca foi testado).
// Quando for implementar:
//   cliPreflight   → LaunchAgent é do usuário (~/Library/LaunchAgents): não
//                    exige root; checar só se o plist existe
//   serviceState   → `launchctl list com.deskpilot.agent`
//   restartService → `launchctl kickstart -k gui/<uid>/com.deskpilot.agent`
//   upgradeAgent   → rodar o install.sh do último release (corrigir antes o
//                    nome do arquivo baixado: o release publica .tar.gz)

import (
	"errors"
	"io"
)

var errCLIUnsupported = errors.New("comandos de manutenção ainda não disponíveis no macOS — use `launchctl unload/load ~/Library/LaunchAgents/com.deskpilot.agent.plist`")

func cliPreflight() error                       { return errCLIUnsupported }
func serviceState() (string, error)             { return "", errCLIUnsupported }
func restartService() error                     { return errCLIUnsupported }
func upgradeAgent(_ *Config, _ io.Writer) error { return errCLIUnsupported }
