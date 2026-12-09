//go:build windows

package main

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const serviceWait = 20 * time.Second

var errNotElevated = errors.New("este comando precisa de privilégios elevados — abra o PowerShell como Administrador")

// cliPreflight: sem elevação, recusa o comando sem executar nada.
func cliPreflight() error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errNotElevated
	}
	return nil
}

func openAgentService() (*mgr.Mgr, *mgr.Service, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, nil, fmt.Errorf("conectar ao gerenciador de serviços: %w", err)
	}
	s, err := m.OpenService(serviceName)
	if err != nil {
		m.Disconnect()
		return nil, nil, fmt.Errorf("serviço %s não encontrado (agente instalado?): %w", serviceName, err)
	}
	return m, s, nil
}

func serviceState() (string, error) {
	m, s, err := openAgentService()
	if err != nil {
		return "", err
	}
	defer m.Disconnect()
	defer s.Close()
	st, err := s.Query()
	if err != nil {
		return "", err
	}
	return stateName(st.State), nil
}

// restartService para e inicia o serviço. Parar NÃO reporta OFF (o PC segue
// ligado); ao subir, o agente reporta ON.
func restartService() error {
	m, s, err := openAgentService()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	defer s.Close()

	st, err := s.Query()
	if err != nil {
		return err
	}
	if st.State != svc.Stopped {
		if st.State != svc.StopPending {
			if _, err := s.Control(svc.Stop); err != nil {
				return fmt.Errorf("parar serviço: %w", err)
			}
		}
		if err := waitState(s, svc.Stopped); err != nil {
			return err
		}
	}
	if err := s.Start(); err != nil {
		return fmt.Errorf("iniciar serviço: %w", err)
	}
	return waitState(s, svc.Running)
}

func waitState(s *mgr.Service, want svc.State) error {
	deadline := time.Now().Add(serviceWait)
	for {
		st, err := s.Query()
		if err != nil {
			return err
		}
		if st.State == want {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("serviço não chegou a %s em %s (estado: %s)", stateName(want), serviceWait, stateName(st.State))
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// upgradeAgent roda o install.ps1 do último release em OUTRA janela e sai:
// o instalador para o agente e substitui este mesmo .exe, o que falharia com
// este processo ainda aberto.
func upgradeAgent(cfg *Config, w io.Writer) error {
	script, err := buildUpgradeScript(cfg)
	if err != nil {
		return err
	}
	if err := startUpgrade(script); err != nil {
		return err
	}
	fmt.Fprintln(w, "atualização iniciada em uma nova janela do PowerShell — confira o resultado lá e depois rode: deskpilot-agent status")
	return nil
}

// startUpgrade abre o PowerShell numa nova janela (herda a elevação deste
// processo) e retorna sem esperar. -NoExit mantém a janela para ler o resultado.
func startUpgrade(script string) error {
	cmd := exec.Command("powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-NoExit", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("abrir PowerShell: %w", err)
	}
	return cmd.Process.Release()
}

func stateName(s svc.State) string {
	switch s {
	case svc.Stopped:
		return "parado"
	case svc.StartPending:
		return "iniciando"
	case svc.StopPending:
		return "parando"
	case svc.Running:
		return "em execução"
	case svc.ContinuePending, svc.PausePending, svc.Paused:
		return "pausado/transição"
	}
	return fmt.Sprintf("desconhecido (%d)", s)
}
