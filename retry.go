package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"
)

// httpStatusError: o servidor RESPONDEU, mas com status de erro. Distingue de
// falhas de rede/DNS (servidor não alcançado), que são as únicas que vale a
// pena repetir rápido — repetir um 401 só gasta requisições.
type httpStatusError struct {
	op   string
	code int
	body string
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("%s: status %d — %s", e.op, e.code, e.body)
}

// serverReached informa se o erro veio de uma resposta do servidor.
func serverReached(err error) bool {
	var hs *httpStatusError
	return errors.As(err, &hs)
}

// isAuthError: token inválido/device removido — não se resolve sozinho.
func isAuthError(err error) bool {
	var hs *httpStatusError
	return errors.As(err, &hs) && (hs.code == http.StatusUnauthorized || hs.code == http.StatusForbidden)
}

// Espera entre tentativas do readCommand. O comando vale 2 min no servidor;
// com DNS lento (ex.: Pi-hole) a primeira consulta pode falhar logo após o WoL.
var readCommandDelays = []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}

// withRetry executa fn, repetindo SÓ falhas de rede/DNS (servidor não
// alcançado), esperando delays[i] entre tentativas — len(delays)+1 no total.
// Se o servidor respondeu com erro, devolve na hora: não gera requisições extras.
func withRetry[T any](what string, delays []time.Duration, sleep func(time.Duration), fn func() (T, error)) (T, error) {
	var zero T
	for attempt := 0; ; attempt++ {
		v, err := fn()
		if err == nil {
			return v, nil
		}
		if serverReached(err) || attempt >= len(delays) {
			return zero, err
		}
		log.Printf("%s falhou (tentativa %d/%d): %v — nova tentativa em %s", what, attempt+1, len(delays)+1, err, delays[attempt])
		sleep(delays[attempt])
	}
}
