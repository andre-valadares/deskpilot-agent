package main

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// fakeClock permite avançar o tempo manualmente nos testes.
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

var (
	errNet    = errors.New("dial tcp: lookup wol.deskpilot.xyz: no such host") // servidor não alcançado
	errServer = &httpStatusError{op: "reportState", code: 500, body: "erro interno"}
	errAuth   = &httpStatusError{op: "reportState", code: 401, body: "token inválido"}
)

func newTestHeartbeat(clock *fakeClock, reportErr *error) (*heartbeat, *int, *atomic.Bool) {
	calls := 0
	paused := &atomic.Bool{}
	hb := newHeartbeat(func() error {
		calls++
		return *reportErr
	}, paused)
	hb.now = clock.now
	return hb, &calls, paused
}

func start() *fakeClock { return &fakeClock{t: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)} }

// tickAfter avança o relógio e roda um tick, devolvendo quantos envios houve no total.
func tickAfter(clock *fakeClock, hb *heartbeat, calls *int, d time.Duration) int {
	clock.advance(d)
	hb.tick()
	return *calls
}

func TestHeartbeat_NaoEnviaAntesDoIntervalo(t *testing.T) {
	clock := start()
	var reportErr error
	hb, calls, _ := newTestHeartbeat(clock, &reportErr)
	hb.scheduleAfter(nil) // startup OK

	if n := tickAfter(clock, hb, calls, 29*time.Minute); n != 0 {
		t.Fatalf("esperava 0 envios antes de 30min, obteve %d", n)
	}
}

func TestHeartbeat_EnviaQuandoVenceEReagenda(t *testing.T) {
	clock := start()
	var reportErr error
	hb, calls, _ := newTestHeartbeat(clock, &reportErr)
	hb.scheduleAfter(nil)

	if n := tickAfter(clock, hb, calls, 30*time.Minute); n != 1 {
		t.Fatalf("esperava 1 envio em 30min, obteve %d", n)
	}
	if n := tickAfter(clock, hb, calls, 1*time.Minute); n != 1 {
		t.Fatalf("esperava continuar em 1 envio, obteve %d", n)
	}
}

// Boot com rede/DNS fora (caso do Pi-hole): tenta a cada 15s. Essas
// tentativas falham dentro do PC e não chegam à AWS.
func TestHeartbeat_BootSemRedeTentaA15Segundos(t *testing.T) {
	clock := start()
	reportErr := errNet
	hb, calls, _ := newTestHeartbeat(clock, &reportErr)
	hb.scheduleAfter(errNet) // startup falhou por DNS

	if n := tickAfter(clock, hb, calls, 14*time.Second); n != 0 {
		t.Fatalf("não deveria tentar antes de 15s, obteve %d", n)
	}
	if n := tickAfter(clock, hb, calls, 1*time.Second); n != 1 {
		t.Fatalf("esperava tentativa aos 15s, obteve %d", n)
	}
	if n := tickAfter(clock, hb, calls, 15*time.Second); n != 2 {
		t.Fatalf("esperava nova tentativa 15s depois, obteve %d", n)
	}

	reportErr = nil // rede subiu
	if n := tickAfter(clock, hb, calls, 15*time.Second); n != 3 {
		t.Fatalf("esperava sucesso na 3ª tentativa, obteve %d", n)
	}
	if n := tickAfter(clock, hb, calls, 15*time.Second); n != 3 {
		t.Fatalf("depois do sucesso deve voltar ao intervalo de 30min, obteve %d", n)
	}
}

// Depois que o servidor já respondeu uma vez, falha de rede usa 5 min.
func TestHeartbeat_SemRedeDepoisDeAlcancarServidorUsa5Minutos(t *testing.T) {
	clock := start()
	var reportErr error
	hb, calls, _ := newTestHeartbeat(clock, &reportErr)
	hb.scheduleAfter(nil)

	reportErr = errNet
	tickAfter(clock, hb, calls, 30*time.Minute) // falha de rede
	if n := tickAfter(clock, hb, calls, 4*time.Minute); n != 1 {
		t.Fatalf("não deveria tentar antes de 5min, obteve %d", n)
	}
	if n := tickAfter(clock, hb, calls, 1*time.Minute); n != 2 {
		t.Fatalf("esperava tentativa após 5min, obteve %d", n)
	}
}

// Servidor respondeu com erro (ex.: 500): não entra no modo rápido de boot.
func TestHeartbeat_ErroDoServidorNoBootUsa5Minutos(t *testing.T) {
	clock := start()
	reportErr := error(errServer)
	hb, calls, _ := newTestHeartbeat(clock, &reportErr)
	hb.scheduleAfter(errServer)

	if n := tickAfter(clock, hb, calls, 4*time.Minute); n != 0 {
		t.Fatalf("erro do servidor não pode usar o retry de 15s, obteve %d", n)
	}
	if n := tickAfter(clock, hb, calls, 1*time.Minute); n != 1 {
		t.Fatalf("esperava tentativa após 5min, obteve %d", n)
	}
}

// Token inválido: 1 tentativa por hora. Antes eram 5 min (~8.600 req/mês por agente quebrado).
func TestHeartbeat_TokenInvalidoEsperaUmaHora(t *testing.T) {
	clock := start()
	reportErr := error(errAuth)
	hb, calls, _ := newTestHeartbeat(clock, &reportErr)
	hb.scheduleAfter(errAuth)

	if n := tickAfter(clock, hb, calls, 59*time.Minute); n != 0 {
		t.Fatalf("com 401 não deveria tentar antes de 1h, obteve %d", n)
	}
	if n := tickAfter(clock, hb, calls, 1*time.Minute); n != 1 {
		t.Fatalf("esperava tentativa após 1h, obteve %d", n)
	}
	if n := tickAfter(clock, hb, calls, 59*time.Minute); n != 1 {
		t.Fatalf("401 de novo deve aguardar mais 1h, obteve %d", n)
	}
}

func TestHeartbeat_PausadoDuranteDesligamento(t *testing.T) {
	clock := start()
	var reportErr error
	hb, calls, paused := newTestHeartbeat(clock, &reportErr)
	hb.scheduleAfter(nil)
	paused.Store(true)

	if n := tickAfter(clock, hb, calls, 2*time.Hour); n != 0 {
		t.Fatalf("heartbeat não pode reportar ON durante o desligamento, obteve %d envios", n)
	}
}

func TestHeartbeat_VoltaDeHibernacaoEnviaNoProximoTick(t *testing.T) {
	clock := start()
	var reportErr error
	hb, calls, _ := newTestHeartbeat(clock, &reportErr)
	hb.scheduleAfter(nil)

	// Máquina hiberna por 3 dias; ao acordar, o relógio de parede salta
	if n := tickAfter(clock, hb, calls, 72*time.Hour); n != 1 {
		t.Fatalf("esperava 1 envio logo após acordar, obteve %d", n)
	}
}

func TestHeartbeat_IntervaloDeclaradoEh30Minutos(t *testing.T) {
	// O servidor usa 2x o valor declarado como limite para considerar OFF.
	if got := int(heartbeatInterval.Seconds()); got != 1800 {
		t.Fatalf("heartbeatSec = %d, esperava 1800", got)
	}
}

func TestHeartbeat_ChecagemLocalCabeNoRetryDeBoot(t *testing.T) {
	// Se a checagem local for mais lenta que o retry de boot, o retry nunca acontece no prazo.
	if heartbeatCheckEvery > heartbeatBootRetry {
		t.Fatalf("heartbeatCheckEvery (%s) precisa ser <= heartbeatBootRetry (%s)", heartbeatCheckEvery, heartbeatBootRetry)
	}
}
