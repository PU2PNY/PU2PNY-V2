package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestR36WifiFailureSaysWhy(t *testing.T) {
	list := "state=SCANNING\nbssid / frequency / signal level / flags / ssid\naa:bb:cc:dd:ee:ff\t2437\t-60\t[WPA2]\tCasa\n"
	for _, c := range [][4]string{
		{"FAIL:auth_timeout", "ALT_RINALDO", list, "essa rede não apareceu na busca: confira o nome e se ela é de 2,4 GHz"},
		{"FAIL:auth_timeout", "Casa", list, "o roteador não respondeu"},
		{"FAIL:auth_timeout", "Casa", "state=4WAY_HANDSHAKE\n" + list, "a senha não foi aceita"},
		{"FAIL:auth_timeout", "Casa", "state=SCANNING\nbssid / frequency\n", "nenhuma rede Wi-Fi foi encontrada"},
		{"FAIL:dhcp_timeout", "Casa", "", "o roteador não deu endereço ao hotspot"},
		{"FAIL:wpa_start", "Casa", "", "FAIL:wpa_start"},
	} {
		if got := wifiFailure(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("%v: %s", c[:3], got)
		}
	}
}

func TestR36RepeatedLinesDoNotHideTheRest(t *testing.T) {
	f := filepath.Join(t.TempDir(), "log")
	s := "M: 2026-12-30 11:08:00.001 start\n"
	for i := 0; i < 500; i++ {
		s += "E: 2026-12-30 11:09:02.227 overflow\n"
	}
	_ = os.WriteFile(f, []byte(s+"I: 2026-12-30 11:09:04.299 stop\n"), 0o600)
	want := "M: 2026-12-30 11:08:00.001 start\nE: 2026-12-30 11:09:02.227 overflow\n   (repetida 500 vezes)\nI: 2026-12-30 11:09:04.299 stop"
	if got := tailLines2(f, 40); got != want {
		t.Fatal(got)
	}
}

func TestR36ReportSaysIfTheRadioWasHeard(t *testing.T) {
	r34Setup(t)
	hist.add(r34Ev("ON4AP", "D-Star", time.Hour))
	if got := radioReport(defaultConfig()); !strings.Contains(got, "ouvidas do rádio pela placa: 0\nrecebidas da rede: 1\n") {
		t.Fatal(got)
	}
	ev := r34Ev("PU2MIZ", "D-Star", time.Minute)
	ev.Direction, ev.BER = "RF", 1.5
	hist.add(ev)
	if got := radioReport(defaultConfig()); !strings.Contains(got, "ouvidas do rádio pela placa: 1\n") || !strings.Contains(got, "rádio D-Star PU2MIZ 3.0s BER=1.5") {
		t.Fatal(got)
	}
}
