package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

const r35IW = "BSS aa:bb:cc:dd:ee:ff(on wlan0)\n\tfreq: 2437\n\tsignal: -50.00 dBm\n\tSSID: Casa\n"

func TestR35ScanOnOrangePi(t *testing.T) {
	d := t.TempDir()
	oldFile, oldEnv, oldIW, oldWPA := wifiScanFile, boardEnvFile, iwScan, wpaScanResults
	t.Cleanup(func() { wifiScanFile, boardEnvFile, iwScan, wpaScanResults = oldFile, oldEnv, oldIW, oldWPA })
	wifiScanFile, boardEnvFile = filepath.Join(d, "scan"), filepath.Join(d, "env")
	calls := ""
	answer := func(string) (string, error) { return "", fmt.Errorf("busy") }
	iwScan = func(a ...string) (string, error) {
		s := "plain "
		if len(a) > 0 {
			s = "force "
		}
		calls += s
		return answer(s)
	}
	wpaScanResults = func() string { return "" }

	// Raspberry: same order as before.
	answer = func(s string) (string, error) {
		if s == "force " {
			return r35IW, nil
		}
		return "", fmt.Errorf("busy")
	}
	if nets, saved, _ := scanNetworks(true); len(nets) != 1 || saved || calls != "plain force " {
		t.Fatal(nets, saved, calls)
	}
	_ = os.Remove(wifiScanFile)

	_ = os.WriteFile(boardEnvFile, []byte("PU2PNY_WIFI_MODS=\"uwe5622_bsp_sdio sprdwl_ng\"\n"), 0o600)
	answer = func(string) (string, error) { return "", fmt.Errorf("not supported") }
	calls = ""
	if nets, _, err := scanNetworks(true); len(nets) != 0 || err == nil || calls != "force " {
		t.Fatal(nets, err, calls)
	}
	_ = os.WriteFile(wifiScanFile, []byte(r35IW), 0o600) // what pu2pny-ap leaves
	if nets, saved, _ := scanNetworks(true); len(nets) != 1 || !saved || nets[0].SSID != "Casa" {
		t.Fatal(nets, saved)
	}
	// First search empty, second one good.
	n := 0
	answer = func(string) (string, error) {
		if n++; n == 1 {
			return "", nil
		}
		return r35IW, nil
	}
	if nets, saved, _ := scanNetworks(false); len(nets) != 1 || saved {
		t.Fatal(nets, saved)
	}
	// Radio busy with wpa_supplicant: its own list.
	answer = func(string) (string, error) { return "", fmt.Errorf("busy") }
	wpaScanResults = func() string {
		return "bssid / frequency / signal level / flags / ssid\naa:bb:cc:dd:ee:ff\t5180\t-60\t[WPA2]\tSítio 5G\n"
	}
	if nets, saved, _ := scanNetworks(false); len(nets) != 1 || saved || nets[0].SSID != "Sítio 5G" || nets[0].Signal != 80 || nets[0].Channel != 36 {
		t.Fatalf("%+v %v", nets, saved)
	}
}

func TestR35TalkerAlias(t *testing.T) {
	setupTestEnv(t)
	oldHist := hist
	hist = newHistStore()
	liveActive, liveHistory = nil, nil
	t.Cleanup(func() { liveActive, liveHistory = nil, nil; hist = oldHist })
	send := func(s string) { recordMQTTMessage("host/json", []byte(s)) }
	send(`{"DMR":{"action":"start","slot":2,"source":"network","src_id":7241465,"src_info":"PU2PNY","dst_id":724,"group":"yes"}}`)
	send(`{"Text":{"mode":"DMR","slot":1,"value":"OUTRO SLOT"}}`)
	send(`{"Text":{"mode":"DMR","slot":2,"value":"(could not decode)"}}`)
	if liveActive == nil || liveActive.TalkerAlias != "" {
		t.Fatalf("%+v", liveActive)
	}
	send(`{"Text":{"mode":"DMR","slot":2,"value":"PU2PNY Dario ?"}}`)
	if liveActive.TalkerAlias != "PU2PNY Dario" {
		t.Fatalf("%q", liveActive.TalkerAlias)
	}
	send(`{"DMR":{"action":"end","slot":2,"duration":3.2,"loss":0,"ber":0}}`)
	if evs, _ := hist.station(true, "PU2PNY", "", 5); len(evs) != 1 || evs[0].TalkerAlias != "PU2PNY Dario" {
		t.Fatalf("%+v", evs)
	}
}

func TestR35RadioTriesAgain(t *testing.T) {
	d := setupTestEnv(t)
	modemMu.Lock() // a restart left by another test must be over
	oldS, oldUp, oldLog, oldTick := radioScript, radioHostUp, radioHostLog, radioTick
	t.Cleanup(func() {
		modemMu.Lock()
		defer modemMu.Unlock()
		radioScript, radioHostUp, radioHostLog, radioTick = oldS, oldUp, oldLog, oldTick
		radioAsked.Store(false)
	})
	radioTick = 5 * time.Millisecond
	radioScript, radioHostLog = filepath.Join(d, "radio"), filepath.Join(d, "host.log")
	calls := filepath.Join(d, "calls")
	// The board misses the command on the first start, as in the report of 30/12/2026.
	_ = os.WriteFile(radioScript, []byte(`#!/bin/sh
echo "$1" >>`+calls+`
case "$1" in
restart) printf 'I: MMDVM protocol version: 1\nE: x The MMDVM is not responding to the SET_FREQ command\n' >`+radioHostLog+` ;;
host) printf 'I: MMDVM protocol version: 1\n' >`+radioHostLog+` ;;
esac
`), 0o755)
	radioHostUp = func() bool { return !strings.Contains(readFile(radioHostLog), "SET_FREQ") }
	modemMu.Unlock()
	if !bringRadioUp() || readFile(calls) != "restart\nhost\ndisplay\n" {
		t.Fatalf("%q", readFile(calls))
	}
	radioHostUp = func() bool { return false }
	_ = os.Remove(calls)
	if bringRadioUp() || readFile(calls) != "restart\nhost\nhost\n" {
		t.Fatalf("%q", readFile(calls))
	}
}

func TestR35BoardNameInPieces(t *testing.T) {
	name := "MMDVM_HS_Dual_Hat-v1.5.2 20201108 dual ADF7021"
	frame := append([]byte{0xE0, byte(4 + len(name)), 0x00, 0x01}, name...)
	got := readModemFrame(iotest.OneByteReader(bytes.NewReader(append(frame, 0xE0, 0x04)))) // 20 reads are not enough one by one
	if len(got) != 20 {
		t.Fatal(len(got))
	}
	got = readModemFrame(io.MultiReader(bytes.NewReader(frame[:16]), bytes.NewReader(frame[16:]), bytes.NewReader([]byte{0xE0, 4})))
	if string(got[4:]) != name {
		t.Fatalf("%q", got)
	}
	if _, v, duplex, _ := classifyModemFirmware(string(got[4:])); v == "simplex" || !duplex {
		t.Fatal(v, duplex)
	}
}

func TestR35NobodyAsksTheBoardWhileTheRadioStarts(t *testing.T) {
	d := setupTestEnv(t)
	port := filepath.Join(d, "port")
	_ = os.WriteFile(port, nil, 0o600)
	modemMu.Lock()
	defer modemMu.Unlock()
	probeModemVersion(port)
	if b, _ := os.ReadFile(port); len(b) != 0 {
		t.Fatal("wrote on the port of the radio")
	}
}
