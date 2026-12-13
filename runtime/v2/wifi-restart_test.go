package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteBootWiFiProfile(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "PU2PNY-WIFI.nmconnection")
	for _, profile := range []string{"[connection]\nid=PU2PNY-WIFI\n", "[connection]\nid=PU2PNY-WIFI\n[wifi]\nssid=Example\n"} {
		if err := writeBootWiFiProfile(dir, []byte(profile)); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(name)
		if err != nil || string(got) != profile {
			t.Fatalf("unexpected keyfile: %q, %v", got, err)
		}
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("keyfile permissions: %v", info.Mode().Perm())
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("temporary keyfiles were left behind: %v, %v", entries, err)
	}
}

func TestWiFiPSK(t *testing.T) {
	const expected = "f42c6fc52df0ebef9ebb4b90b38a5f902e83fe1b135a70e23aed762e9710a12e"
	for _, input := range []string{"password", expected} {
		got, err := wifiPSK("IEEE", input)
		if err != nil || got != expected {
			t.Fatalf("Wi-Fi key test vector: %q, %v", got, err)
		}
	}
	if _, err := wifiPSK("IEEE", "curta"); err == nil {
		t.Fatal("accepted invalid passphrase")
	}
}

func TestWiFiLinkMatchesSSID(t *testing.T) {
	for _, tt := range []struct {
		link   string
		wanted string
		match  bool
	}{
		{"Connected to aa:bb:cc:dd:ee:ff (on wlan0)\n\tSSID: Rede Casa\n", "Rede Casa", true},
		{"Connected to aa:bb:cc:dd:ee:ff (on wlan0)\n\tSSID: Rede Casa 2\n", "Rede Casa", false},
		{"Not connected.\n", "Rede Casa", false},
	} {
		if got := wifiLinkMatchesSSID(tt.link, tt.wanted); got != tt.match {
			t.Errorf("wifiLinkMatchesSSID(%q, %q) = %v, want %v", tt.link, tt.wanted, got, tt.match)
		}
	}
}
