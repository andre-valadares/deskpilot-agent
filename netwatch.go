package main

import (
	"log"
	"slices"
	"sync/atomic"
	"time"
)

// Frequência com que interfaces de rede e MACs são reavaliados. O agente sobe
// no boot (tarefa AtStartup), muitas vezes ANTES de a placa de rede ter IP
// (DHCP/DNS lentos). Avaliar só na inicialização deixava o agente surdo até
// ser reiniciado. Reavaliar periodicamente cobre boot, renovação de DHCP,
// cabo reconectado e volta de hibernação.
const interfaceRescanEvery = 30 * time.Second

// macSet guarda os MACs locais e pode ser atualizado enquanto os listeners
// leem — a placa de rede pode ser enumerada depois que o agente subiu.
type macSet struct {
	v atomic.Pointer[[]string]
}

func (m *macSet) Set(macs []string) {
	cp := slices.Clone(macs)
	m.v.Store(&cp)
}

func (m *macSet) List() []string {
	if p := m.v.Load(); p != nil {
		return *p
	}
	return nil
}

func (m *macSet) Contains(mac string) bool {
	return containsMAC(m.List(), mac)
}

// refreshMACs reavalia periodicamente os MACs locais e registra mudanças.
func refreshMACs(macs *macSet) {
	t := time.NewTicker(interfaceRescanEvery)
	defer t.Stop()
	for range t.C {
		current, err := ownMACAddresses()
		if err != nil {
			continue
		}
		if !slices.Equal(current, macs.List()) {
			log.Printf("MACs monitorados atualizados: %v", current)
			macs.Set(current)
		}
	}
}

// diffIPs compara os IPs já conhecidos (com listener ativo ou que já falharam)
// com os IPs atuais e devolve quais precisam de listener novo e quais sumiram.
func diffIPs(known map[string]bool, current []string) (add, remove []string) {
	seen := make(map[string]bool, len(current))
	for _, ip := range current {
		seen[ip] = true
		if !known[ip] {
			add = append(add, ip)
		}
	}
	for ip := range known {
		if !seen[ip] {
			remove = append(remove, ip)
		}
	}
	slices.Sort(remove)
	return add, remove
}
