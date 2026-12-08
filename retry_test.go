package main

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func recordSleeps() (*[]time.Duration, func(time.Duration)) {
	var slept []time.Duration
	return &slept, func(d time.Duration) { slept = append(slept, d) }
}

func TestWithRetry_SucessoDePrimeiraNaoEspera(t *testing.T) {
	slept, sleep := recordSleeps()
	v, err := withRetry("op", readCommandDelays, sleep, func() (string, error) { return "TurnOff", nil })

	if err != nil || v != "TurnOff" || len(*slept) != 0 {
		t.Fatalf("v=%q err=%v sleeps=%v", v, err, *slept)
	}
}

func TestWithRetry_RepeteFalhaDeRedeAteDarCerto(t *testing.T) {
	slept, sleep := recordSleeps()
	calls := 0
	v, err := withRetry("op", readCommandDelays, sleep, func() (string, error) {
		calls++
		if calls < 3 {
			return "", errors.New("lookup wol.deskpilot.xyz: no such host")
		}
		return "TurnOff", nil
	})

	if err != nil || v != "TurnOff" {
		t.Fatalf("v=%q err=%v", v, err)
	}
	if want := readCommandDelays[:2]; !reflect.DeepEqual(*slept, want) {
		t.Fatalf("esperas = %v, esperava %v", *slept, want)
	}
}

// Servidor respondeu (401, 500...): repetir só gastaria requisições na AWS.
func TestWithRetry_NaoRepeteQuandoServidorRespondeuComErro(t *testing.T) {
	for _, code := range []int{401, 404, 500} {
		slept, sleep := recordSleeps()
		calls := 0
		_, err := withRetry("op", readCommandDelays, sleep, func() (string, error) {
			calls++
			return "", &httpStatusError{op: "readCommand", code: code}
		})

		if err == nil || calls != 1 || len(*slept) != 0 {
			t.Fatalf("status %d: calls=%d sleeps=%v err=%v — não deveria repetir", code, calls, *slept, err)
		}
	}
}

func TestWithRetry_DesisteDepoisDoLimite(t *testing.T) {
	_, sleep := recordSleeps()
	calls := 0
	_, err := withRetry("op", readCommandDelays, sleep, func() (string, error) {
		calls++
		return "", errors.New("rede fora")
	})

	if err == nil || calls != len(readCommandDelays)+1 {
		t.Fatalf("calls=%d err=%v, esperava %d tentativas", calls, err, len(readCommandDelays)+1)
	}
}

func TestReadCommandDelays_CabemNaValidadeDoComando(t *testing.T) {
	// O servidor descarta comandos com mais de 2 min. As esperas somadas ficam
	// bem abaixo disso, deixando margem para os timeouts HTTP.
	var total time.Duration
	for _, d := range readCommandDelays {
		total += d
	}
	if total > 45*time.Second {
		t.Fatalf("esperas somam %s — risco de estourar a validade de 2 min do comando", total)
	}
}

func TestErroClassificacao(t *testing.T) {
	if serverReached(errors.New("no such host")) {
		t.Fatal("falha de rede não é resposta do servidor")
	}
	if !serverReached(&httpStatusError{code: 500}) {
		t.Fatal("status HTTP é resposta do servidor")
	}
	if !isAuthError(&httpStatusError{code: 401}) || isAuthError(&httpStatusError{code: 500}) {
		t.Fatal("só 401/403 são erro de autenticação")
	}
}
