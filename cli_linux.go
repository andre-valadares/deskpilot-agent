//go:build linux

package main

// CLI no Linux: AINDA NÃO IMPLEMENTADO (agente Linux nunca foi testado).
// Quando for implementar:
//   cliPreflight   → os.Geteuid() == 0 (serviço systemd é de sistema)
//   serviceState   → `systemctl is-active deskpilot-agent`
//   restartService → `systemctl restart deskpilot-agent`
//   upgradeAgent   → rodar o install.sh do último release (corrigir antes o
//                    nome do arquivo baixado: o release publica .tar.gz)

import (
	"errors"
	"io"
)

var errCLIUnsupported = errors.New("comandos de manutenção ainda não disponíveis no Linux — use `sudo systemctl restart deskpilot-agent`")

func cliPreflight() error                       { return errCLIUnsupported }
func serviceState() (string, error)             { return "", errCLIUnsupported }
func restartService() error                     { return errCLIUnsupported }
func upgradeAgent(_ *Config, _ io.Writer) error { return errCLIUnsupported }
