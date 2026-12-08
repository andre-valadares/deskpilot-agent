//go:build !windows

package main

// Linux/macOS: systemd/launchd enviam SIGTERM no desligamento, tratado em
// agent.handleSignals — não há serviço específico a registrar.
func runAsService(*agent) bool { return false }
