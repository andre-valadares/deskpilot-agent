package main

import (
	"reflect"
	"testing"
)

func set(ips ...string) map[string]bool {
	m := map[string]bool{}
	for _, ip := range ips {
		m[ip] = true
	}
	return m
}

func TestDiffIPs(t *testing.T) {
	cases := []struct {
		name               string
		known              map[string]bool
		current            []string
		wantAdd, wantRemov []string
	}{
		{"boot sem rede", set(), nil, nil, nil},
		{"Ethernet ganhou IP depois do boot", set(), []string{"23.9.107.20"}, []string{"23.9.107.20"}, nil},
		{"nada mudou", set("23.9.107.20"), []string{"23.9.107.20"}, nil, nil},
		{"DHCP trocou o IP", set("23.9.107.20"), []string{"23.9.107.31"}, []string{"23.9.107.31"}, []string{"23.9.107.20"}},
		{"cabo desconectado", set("23.9.107.20"), nil, nil, []string{"23.9.107.20"}},
		{"adaptador virtual + Ethernet tardia", set("172.20.0.1"), []string{"172.20.0.1", "23.9.107.20"}, []string{"23.9.107.20"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			add, remove := diffIPs(c.known, c.current)
			if !reflect.DeepEqual(add, c.wantAdd) || !reflect.DeepEqual(remove, c.wantRemov) {
				t.Fatalf("add=%v remove=%v, esperava add=%v remove=%v", add, remove, c.wantAdd, c.wantRemov)
			}
		})
	}
}

func TestMacSet(t *testing.T) {
	var m macSet
	if m.Contains("18:C0:4D:87:E4:77") {
		t.Fatal("conjunto vazio não deveria conter nada")
	}

	original := []string{"FC:B3:BC:D3:9B:C7"}
	m.Set(original)
	original[0] = "alterado" // Set guarda uma cópia
	if !m.Contains("FC:B3:BC:D3:9B:C7") {
		t.Fatal("Set deveria guardar uma cópia independente")
	}

	// Placa nova enumerada depois do boot
	m.Set([]string{"FC:B3:BC:D3:9B:C7", "18:C0:4D:87:E4:77"})
	if !m.Contains("18:C0:4D:87:E4:77") {
		t.Fatal("MAC atualizado não reconhecido")
	}
}
