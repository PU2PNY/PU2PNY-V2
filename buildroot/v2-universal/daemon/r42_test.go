package main

import (
	"net"
	"testing"
)

func TestR42NamesOnOwnNetwork(t *testing.T) {
	for _, name := range []string{"pu2pny-v2.local", "pu2pny-v2-2.local", "pu2pny-v2-3.local", "pu2pny-v2-4.local"} {
		r := handleMDNSQuery(mdnsQuestion(name), net.IPv4(10, 43, 0, 1))
		if len(r) != 1 {
			t.Fatalf("%s não abre na rede própria", name)
		}
	}
}

func TestR42UnpluggedCable(t *testing.T) {
	if !unpluggedCable("eth0", net.FlagUp) || unpluggedCable("eth0", net.FlagUp|net.FlagRunning) || unpluggedCable("wlan0", net.FlagUp) {
		t.Fatal("cabo solto")
	}
}
