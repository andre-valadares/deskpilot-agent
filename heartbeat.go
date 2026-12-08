package main

import (
	"log"
	"sync/atomic"
	"time"
)

const (
	// Intervalo entre sinais de vida. Do lado do servidor, sem sinal em
	// 2x este intervalo (60 min) o device passa a ser considerado OFF.
	heartbeatInterval = 30 * time.Minute
	// Espera antes de tentar de novo após falha (rede fora, API indisponível).
	heartbeatRetry = 5 * time.Minute
	// Enquanto o servidor NUNCA foi alcançado (boot com rede/DNS subindo),
	// tenta com mais frequência. Essas tentativas falham dentro do PC (sem
	// rede/DNS) e não chegam à AWS — não consomem requisições.
	heartbeatBootRetry = 15 * time.Second
	// Token inválido (401/403): não se resolve sozinho. Espera longa para não
	// gastar requisições — o usuário precisa reinstalar com o token novo.
	heartbeatAuthRetry = 1 * time.Hour
	// Frequência da checagem local. Não gera tráfego: só envia quando vencido.
	// Checar pelo relógio de parede com frequência detecta a volta de
	// hibernação/Inicialização Rápida rapidamente — timers do Go no Windows
	// podem não contar o tempo em que a máquina dormiu.
	heartbeatCheckEvery = 15 * time.Second
)

type heartbeat struct {
	interval  time.Duration
	retry     time.Duration
	bootRetry time.Duration
	authRetry time.Duration
	reached   bool // o servidor já respondeu ao menos uma vez (com sucesso ou erro)
	now       func() time.Time
	report    func() error
	paused    *atomic.Bool // true durante o desligamento — nunca reportar ON depois do OFF
	next      time.Time
}

func newHeartbeat(report func() error, paused *atomic.Bool) *heartbeat {
	return &heartbeat{
		interval:  heartbeatInterval,
		retry:     heartbeatRetry,
		bootRetry: heartbeatBootRetry,
		authRetry: heartbeatAuthRetry,
		now:       time.Now,
		report:    report,
		paused:    paused,
	}
}

// wallNow descarta a leitura monotônica para que as comparações usem o
// relógio de parede, que avança durante suspensão/hibernação.
func (h *heartbeat) wallNow() time.Time {
	return h.now().Round(0)
}

// scheduleAfter agenda o próximo envio conforme o resultado do último reporte:
//   - sucesso                        → intervalo normal (30 min)
//   - 401/403 (token inválido)       → 1 h
//   - outro erro do servidor (5xx…)  → 5 min
//   - rede/DNS, servidor nunca visto → 15 s (boot; não chega à AWS)
//   - rede/DNS depois de já ter visto o servidor → 5 min
func (h *heartbeat) scheduleAfter(err error) {
	if err == nil || serverReached(err) {
		h.reached = true
	}
	switch {
	case err == nil:
		h.next = h.wallNow().Add(h.interval)
	case isAuthError(err):
		h.next = h.wallNow().Add(h.authRetry)
	case !h.reached:
		h.next = h.wallNow().Add(h.bootRetry)
	default:
		h.next = h.wallNow().Add(h.retry)
	}
}

// tick envia o sinal de vida se estiver vencido.
func (h *heartbeat) tick() {
	if h.paused.Load() {
		return
	}
	if h.wallNow().Before(h.next) {
		return
	}
	err := h.report()
	h.scheduleAfter(err)
	if err != nil {
		log.Printf("heartbeat falhou: %v — nova tentativa às %s", err, h.next.Format("15:04:05"))
		return
	}
	log.Println("heartbeat: OK")
}

func (h *heartbeat) run() {
	t := time.NewTicker(heartbeatCheckEvery)
	defer t.Stop()
	for range t.C {
		h.tick()
	}
}
