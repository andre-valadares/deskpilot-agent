package main

import (
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

// recorder registra a ordem das chamadas de reporte e shutdown.
type recorder struct {
	events    []string
	reportErr error
	shutErr   error
}

func (r *recorder) report(state string) error {
	r.events = append(r.events, "report:"+state)
	return r.reportErr
}

func (r *recorder) shutdown() error {
	r.events = append(r.events, "shutdown")
	return r.shutErr
}

func TestExecuteTurnOff_ReportaOFFAntesDoShutdown(t *testing.T) {
	r := &recorder{}
	var shuttingDown atomic.Bool

	executeTurnOff(r.report, r.shutdown, &shuttingDown)

	want := []string{"report:OFF", "shutdown"}
	if !reflect.DeepEqual(r.events, want) {
		t.Fatalf("ordem = %v, esperava %v", r.events, want)
	}
	if !shuttingDown.Load() {
		t.Fatal("shuttingDown deveria continuar true após shutdown iniciado")
	}
}

func TestExecuteTurnOff_DesligaMesmoSeReporteFalhar(t *testing.T) {
	r := &recorder{reportErr: errors.New("rede fora")}
	var shuttingDown atomic.Bool

	executeTurnOff(r.report, r.shutdown, &shuttingDown)

	want := []string{"report:OFF", "shutdown"}
	if !reflect.DeepEqual(r.events, want) {
		t.Fatalf("ordem = %v, esperava %v", r.events, want)
	}
}

func TestExecuteTurnOff_ShutdownFalhaRevertePraON(t *testing.T) {
	r := &recorder{shutErr: errors.New("acesso negado")}
	var shuttingDown atomic.Bool

	executeTurnOff(r.report, r.shutdown, &shuttingDown)

	want := []string{"report:OFF", "shutdown", "report:ON"}
	if !reflect.DeepEqual(r.events, want) {
		t.Fatalf("ordem = %v, esperava %v", r.events, want)
	}
	if shuttingDown.Load() {
		t.Fatal("shuttingDown deveria voltar a false para o heartbeat retomar")
	}
}

func TestReportOffOnce_ReportaNoDesligamentoManual(t *testing.T) {
	var shuttingDown atomic.Bool
	calls := 0

	reported := reportOffOnce(&shuttingDown, "desligamento do Windows", func() error { calls++; return nil })

	if !reported || calls != 1 || !shuttingDown.Load() {
		t.Fatalf("reported=%v calls=%d shuttingDown=%v", reported, calls, shuttingDown.Load())
	}
}

// O próprio agente executou o TurnOff (já reportou OFF) e o Windows avisa o
// desligamento em seguida: não pode reportar de novo.
func TestReportOffOnce_NaoDuplicaDepoisDoTurnOff(t *testing.T) {
	r := &recorder{}
	var shuttingDown atomic.Bool
	executeTurnOff(r.report, r.shutdown, &shuttingDown)

	calls := 0
	reported := reportOffOnce(&shuttingDown, "desligamento do Windows", func() error { calls++; return nil })

	if reported || calls != 0 {
		t.Fatalf("aviso duplicado: reported=%v calls=%d", reported, calls)
	}
}

// Shutdown do TurnOff falhou (PC segue ligado): um desligamento manual
// posterior precisa reportar OFF normalmente.
func TestReportOffOnce_ReportaSeTurnOffAnteriorFalhou(t *testing.T) {
	r := &recorder{shutErr: errors.New("acesso negado")}
	var shuttingDown atomic.Bool
	executeTurnOff(r.report, r.shutdown, &shuttingDown)

	calls := 0
	reported := reportOffOnce(&shuttingDown, "desligamento do Windows", func() error { calls++; return nil })

	if !reported || calls != 1 {
		t.Fatalf("reported=%v calls=%d — deveria reportar", reported, calls)
	}
}

func TestShutdownHTTPClient_TimeoutCurto(t *testing.T) {
	// Nunca segurar o desligamento do Windows esperando a rede
	if shutdownHTTPClient.Timeout > 10*time.Second {
		t.Fatalf("timeout de %s é longo demais para o aviso de desligamento", shutdownHTTPClient.Timeout)
	}
}
