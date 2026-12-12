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
