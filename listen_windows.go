//go:build windows

package main

import (
	"context"
	"encoding/binary"
	"log"
	"net"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const sioRcvAll = 0x98000001 // SIO_RCVALL — promiscuous mode, recebe directed broadcast

// runWoLListener mantém um listener SIO_RCVALL por IPv4 local e reavalia as
// interfaces a cada interfaceRescanEvery. O agente sobe no boot, muitas vezes
// antes de a placa ter IP: escolher as interfaces uma única vez deixava o
// agente surdo até ser reiniciado.
func runWoLListener(macs *macSet, onWoL func()) {
	var mu sync.Mutex
	active := map[string]net.PacketConn{} // IP → listener em execução
	failed := map[string]bool{}           // IPs onde SIO_RCVALL falhou (não tenta a cada ciclo)
	fallbackStarted := false

	scan := func() {
		mu.Lock()
		defer mu.Unlock()

		known := make(map[string]bool, len(active)+len(failed))
		for ip := range active {
			known[ip] = true
		}
		for ip := range failed {
			known[ip] = true
		}

		add, remove := diffIPs(known, localIPv4s())

		for _, ip := range remove {
			if conn, ok := active[ip]; ok {
				log.Printf("listener: IP %s saiu — encerrando listener", ip)
				conn.Close() // runRawLoop retorna ao falhar a leitura
				delete(active, ip)
			}
			delete(failed, ip)
		}

		for _, ip := range add {
			conn, err := net.ListenPacket("ip4:0", ip)
			if err != nil {
				log.Printf("ip4:0 em %s falhou: %v", ip, err)
				failed[ip] = true
				continue
			}
			if ok := enableRcvAll(conn); !ok {
				conn.Close()
				failed[ip] = true
				continue
			}
			log.Printf("listener: SIO_RCVALL ativo em %s (inclui directed broadcast)", ip)
			active[ip] = conn
			go func(ip string, conn net.PacketConn) {
				runRawLoop(conn, macs, onWoL)
				// Saiu por erro (não por remoção): libera para ser recriado no próximo ciclo
				mu.Lock()
				if active[ip] == conn {
					delete(active, ip)
				}
				mu.Unlock()
			}(ip, conn)
		}

		// Fallback só quando nenhuma interface aceita SIO_RCVALL. Fica ativo
		// depois de iniciado; WoL duplicado é descartado pelo atomic.Bool do main.
		if len(active) == 0 && !fallbackStarted && (len(failed) > 0 || len(add) > 0) {
			fallbackStarted = true
			log.Println("SIO_RCVALL indisponível nas interfaces atuais — iniciando ip4:17 fallback")
			go runIP17Listener(macs, onWoL)
		}
		if len(active) == 0 && len(failed) == 0 {
			log.Printf("listener: nenhuma interface com IPv4 ainda — nova verificação em %s", interfaceRescanEvery)
		}
	}

	scan()
	t := time.NewTicker(interfaceRescanEvery)
	defer t.Stop()
	for range t.C {
		scan()
	}
}

func enableRcvAll(conn net.PacketConn) bool {
	ipConn, ok := conn.(*net.IPConn)
	if !ok {
		return false
	}
	raw, err := ipConn.SyscallConn()
	if err != nil {
		return false
	}
	var success bool
	_ = raw.Control(func(fd uintptr) {
		enable := uint32(1)
		var returned uint32
		err := windows.WSAIoctl(
			windows.Handle(fd), sioRcvAll,
			(*byte)(unsafe.Pointer(&enable)), 4,
			nil, 0, &returned, nil, 0,
		)
		if err != nil {
			log.Printf("WSAIoctl SIO_RCVALL: %v", err)
		} else {
			success = true
		}
	})
	return success
}

func runRawLoop(conn net.PacketConn, macs *macSet, onWoL func()) {
	defer conn.Close()
	// Go strips the IP header on Windows raw sockets (confirmed via hex dumps).
	// Layout: [srcPort:2][dstPort:2][len:2][cksum:2][payload...]
	buf := make([]byte, 65536)
	for {
		n, addr, err := conn.ReadFrom(buf)
		if err != nil {
			log.Printf("erro lendo SIO_RCVALL: %v", err)
			return
		}
		pkt := buf[:n]
		if len(pkt) < 8+102 {
			continue
		}
		if binary.BigEndian.Uint16(pkt[2:4]) != 9 {
			continue
		}
		payload := pkt[8:]
		log.Printf("SIO_RCVALL candidato WoL de %s, %d bytes payload", addr, len(payload))
		mac := extractMACFromWoL(payload)
		if mac == "" {
			log.Printf("UDP:9 de %s — não é magic packet válido", addr)
			continue
		}
		if !macs.Contains(mac) {
			log.Printf("WoL de %s ignorado — MAC %s não pertence a este host", addr, mac)
			continue
		}
		log.Printf("WoL recebido de %s para %s", addr, mac)
		onWoL()
	}
}

// runIP17Listener — fallback: raw socket sem SIO_RCVALL
// Go's ip4:17 no Windows entrega UDP sem cabeçalho IP: [0:2] src port | [2:4] dst port | [8:] payload
func runIP17Listener(macs *macSet, onWoL func()) {
	conn, err := net.ListenPacket("ip4:17", "0.0.0.0")
	if err != nil {
		log.Printf("ip4:17 falhou: %v — usando UDP fallback final", err)
		runUDPWoLListener(macs, onWoL)
		return
	}
	defer conn.Close()
	log.Println("listener: ip4:17 ativo (sem IP header)")

	buf := make([]byte, 65536)
	for {
		n, addr, err := conn.ReadFrom(buf)
		if err != nil {
			log.Printf("erro lendo ip4:17: %v", err)
			continue
		}
		if n < 8 {
			continue
		}
		if binary.BigEndian.Uint16(buf[2:4]) != 9 {
			continue
		}
		payload := buf[8:n]
		if len(payload) < 102 {
			continue
		}
		mac := extractMACFromWoL(payload)
		if mac == "" || !macs.Contains(mac) {
			continue
		}
		log.Printf("WoL recebido de %s para %s", addr, mac)
		onWoL()
	}
}

func runUDPWoLListener(macs *macSet, onWoL func()) {
	lc := net.ListenConfig{
		Control: func(network, address string, c syscall.RawConn) error {
			return c.Control(func(fd uintptr) {
				_ = windows.SetsockoptInt(windows.Handle(fd), windows.SOL_SOCKET, windows.SO_BROADCAST, 1)
			})
		},
	}
	conn, err := lc.ListenPacket(context.Background(), "udp4", ":9")
	if err != nil {
		log.Fatalf("erro ao escutar UDP:9: %v", err)
	}
	defer conn.Close()
	log.Println("listener: UDP :9 ativo (último fallback)")

	buf := make([]byte, 102)
	for {
		n, addr, err := conn.ReadFrom(buf)
		if err != nil {
			log.Printf("erro lendo UDP: %v", err)
			continue
		}
		if n < 102 {
			continue
		}
		mac := extractMACFromWoL(buf[:n])
		if mac == "" || !macs.Contains(mac) {
			continue
		}
		log.Printf("WoL recebido de %s para %s", addr, mac)
		onWoL()
	}
}

func localIPv4s() []string {
	ifaces, _ := net.Interfaces()
	var ips []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 ||
			iface.Flags&net.FlagUp == 0 ||
			iface.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, addr := range addrs {
			ipnet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipnet.IP.To4()
			if ip4 == nil || ip4[0] == 169 { // descarta link-local
				continue
			}
			ips = append(ips, ip4.String())
		}
	}
	return ips
}
