package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

var httpClient = &http.Client{Timeout: 15 * time.Second}

// Usado no aviso de desligamento do sistema: timeout curto para nunca segurar
// o desligamento do Windows (ou systemd) esperando a rede.
var shutdownHTTPClient = &http.Client{Timeout: 8 * time.Second}

func reportState(cfg *Config, state string) error {
	return reportStateWith(httpClient, cfg, state)
}

func reportStateWith(client *http.Client, cfg *Config, state string) error {
	url := cfg.ApiURL + "/api/agent"
	log.Printf("reportState: POST %s state=%s", url, state)
	// heartbeatSec declara que este agente envia sinais de vida periódicos.
	// O servidor só aplica a regra "sem sinal em 2x o intervalo → OFF" para
	// agentes que declaram o campo — agentes antigos mantêm o comportamento atual.
	body := fmt.Sprintf(`{"token":%q,"state":%q,"heartbeatSec":%d}`, cfg.Token, state, int(heartbeatInterval.Seconds()))
	resp, err := client.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		return fmt.Errorf("reportState: %w", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return &httpStatusError{op: "reportState", code: resp.StatusCode, body: strings.TrimSpace(string(b))}
	}
	log.Printf("reportState: resposta %d", resp.StatusCode)
	return nil
}

func readCommand(cfg *Config) (string, error) {
	url := cfg.ApiURL + "/api/agent?token=" + cfg.Token
	log.Printf("readCommand: GET %s", url)
	resp, err := httpClient.Get(url)
	if err != nil {
		return "", fmt.Errorf("readCommand: %w", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return "", &httpStatusError{op: "readCommand", code: resp.StatusCode, body: strings.TrimSpace(string(b))}
	}
	log.Printf("readCommand: resposta %d body=%s", resp.StatusCode, strings.TrimSpace(string(b)))
	var result struct {
		PendingCommand *string `json:"pendingCommand"`
	}
	if err := json.Unmarshal(b, &result); err != nil {
		return "", fmt.Errorf("readCommand: decode: %w", err)
	}
	if result.PendingCommand == nil {
		return "", nil
	}
	return *result.PendingCommand, nil
}

// readCommandWithRetry repete o readCommand só em falhas de rede/DNS (ex.:
// Pi-hole lento logo após o WoL), dentro da janela de validade do comando.
func readCommandWithRetry(cfg *Config) (string, error) {
	return withRetry("readCommand", readCommandDelays, time.Sleep, func() (string, error) {
		return readCommand(cfg)
	})
}
