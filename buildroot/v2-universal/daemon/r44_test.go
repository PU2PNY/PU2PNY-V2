package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestR44NXDNOwner(t *testing.T) {
	from := authEnv(t)
	home := from("192.168.0.10")
	home.do("POST", "/api/auth", `{"action":"login","password":"pu2pny73","new":"minha antena"}`)
	c := loadConfig()
	c.Callsign, c.DMRID, c.Protocol, c.Public, c.RXHz, c.TXHz = "PU2PNY", "7241465", "NXDN", true, 433125000, 433125000
	if err := saveConfig(c); err != nil {
		t.Fatal(err)
	}
	nxdn := func() string { return section(readFile(filepath.Join(mmdvmDir, "MMDVM-Host.ini")), "NXDN") }
	if strings.Contains(nxdn(), "Id=") {
		t.Errorf("an unknown ID was written:\n%s", nxdn())
	}
	for _, bad := range []int{0, -1, 65520, 7241465} {
		if code, b := home.do("POST", "/api/config", fmt.Sprintf(`{"access":"private","nxdn_id":%d}`, bad)); code != 400 {
			t.Errorf("%d: %d %v", bad, code, b)
		}
	}
	if code, b := home.do("POST", "/api/config", `{"access":"private","nxdn_id":12345}`); code != 200 {
		t.Fatalf("%d %v", code, b)
	}
	if s := nxdn(); !strings.Contains(s, "Id=12345\n") || !strings.Contains(s, "SelfOnly=1") {
		t.Errorf("owner missing:\n%s", s)
	}
	// Changing only the access keeps the ID.
	home.do("POST", "/api/config", `{"access":"public"}`)
	if s := nxdn(); loadConfig().NXDNID != 12345 || !strings.Contains(s, "SelfOnly=0") {
		t.Errorf("after public:\n%s", s)
	}
}
