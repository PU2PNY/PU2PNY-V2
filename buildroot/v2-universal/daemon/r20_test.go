package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func r20Reset() {
	liveMu.Lock()
	liveActive, liveHistory = nil, nil
	liveMu.Unlock()
}

func TestR20DStarLetters(t *testing.T) {
	r20Reset()
	defer r20Reset()
	// Same order and format as MMDVM-Host: the log line first, then the cut JSON.
	recordMQTTMessage("host/log", []byte("M: 2026-12-28 11:00:00.000 D-Star, received network header from PU2PNY C/ID51 to CQCQCQ   via XLX026 D"))
	recordMQTTMessage("host/json", []byte(`{"D-Star":{"source":"network","action":"start","src_callsign":"PU2PNY","src_ext":"ID51","dst_callsign":"CQCQCQ","reflector":"XLX026"}}`))
	liveMu.Lock()
	ev := *liveActive
	liveMu.Unlock()
	if ev.Callsign != "PU2PNY" || ev.CallModule != "C" || ev.Module != "D" || ev.Gateway != "XLX026" {
		t.Fatalf("%+v", ev)
	}
	recordMQTTMessage("host/json", []byte(`{"D-Star":{"action":"end","duration":4.2,"loss":0}}`))
	liveMu.Lock()
	if len(liveHistory) != 1 || liveHistory[0].CallModule != "C" || liveHistory[0].Module != "D" {
		t.Fatalf("%+v", liveHistory)
	}
	liveMu.Unlock()
	// A header from another station never lends its letter.
	recordMQTTMessage("host/json", []byte(`{"D-Star":{"source":"rf","action":"start","src_callsign":"PY2AAA","src_ext":"9700","dst_callsign":"CQCQCQ","reflector":""}}`))
	liveMu.Lock()
	defer liveMu.Unlock()
	if liveActive.CallModule != "" {
		t.Fatalf("%+v", liveActive)
	}
}

func TestR20ModuleFollowsRealLink(t *testing.T) {
	dir := t.TempDir()
	old := dstarLogP
	dstarLogP = filepath.Join(dir, "d.log")
	defer func() { dstarLogP = old }()
	c := Config{Protocol: "DSTAR", Module: "C"}
	if m := linkedModule(c); m != "C" {
		t.Fatal(m)
	}
	_ = os.WriteFile(dstarLogP, []byte("DCS link to XLX026 E established\n"), 0o644)
	if m := linkedModule(c); m != "E" {
		t.Fatal(m)
	}
}

func TestR20RSSINeedsCorrectedHost(t *testing.T) {
	oldDir, oldMark := mmdvmDir, rssiHostMark
	mmdvmDir = t.TempDir()
	rssiHostMark = filepath.Join(mmdvmDir, "mark")
	defer func() { mmdvmDir, rssiHostMark = oldDir, oldMark }()
	if s := renderMMDVMHostINI(defaultConfig()); strings.Contains(s, "RSSIMappingFile") || strings.Contains(s, "%!") {
		t.Fatal(s)
	}
	_ = os.WriteFile(rssiHostMark, []byte("1"), 0o644)
	if s := renderMMDVMHostINI(defaultConfig()); !strings.Contains(s, "RSSIMappingFile="+rssiMapPath()+"\nTrace=0") {
		t.Fatal(s)
	}
}

func TestR20LossRaisesBufferOnce(t *testing.T) {
	r20Reset()
	oldQ, oldA := lossQuiet, lossApply
	n := make(chan bool, 9)
	lossQuiet, lossApply = 20*time.Millisecond, func() { n <- true }
	defer func() { lossQuiet, lossApply = oldQ, oldA }()
	noteNetworkLoss("DSTAR", 50, 10)
	noteNetworkLoss("DMR", 50, 1) // too short
	noteNetworkLoss("DMR", 5, 10)
	noteNetworkLoss("DMR", 0, 10)
	noteNetworkLoss("DMR", 5, 10)
	select {
	case <-n:
		t.Fatal("cedo demais")
	case <-time.After(80 * time.Millisecond):
	}
	noteNetworkLoss("DMR", 5, 10)
	select {
	case <-n:
	case <-time.After(3 * time.Second):
		t.Fatal("não aumentou")
	}
}

func TestR20NextionShowsWhatWasApplied(t *testing.T) {
	r20Reset()
	os1, oh, ow, oc := nxSend, nxHostOn, nxWait, nxConfirmShow
	t.Cleanup(func() { nxSend, nxHostOn, nxWait, nxConfirmShow = os1, oh, ow, oc })
	nxHostOn, nxWait, nxConfirmShow = func() bool { return true }, 60*time.Millisecond, 10*time.Millisecond
	var sent []string
	nxSend = func(f []byte) {
		s := strings.TrimRight(string(f), "\xff")
		sent = append(sent, s)
		if s == "connect" {
			go noteNextionReply([]byte("comok 1,101,NX4024T032_011R,163,61488,E460,4194304\xff\xff\xff"))
		}
	}
	confirmNextion(DisplayConfig{Type: "nextion", Connection: "modem", Layout: 2})
	all := strings.Join(sent, "\n")
	i, j := strings.Index(all, `t0.txt="ON7LDS L2"`), strings.Index(all, `t1.txt="NX4024T032_011R"`)
	if i < 0 || j < i || !strings.HasSuffix(all, `t1.txt="MMDVM IDLE"`) {
		t.Fatal(all)
	}
}

func TestR20ShortCallRestartsQuietTime(t *testing.T) {
	r20Reset()
	defer r20Reset()
	begin := time.Now()
	done := make(chan time.Duration, 1)
	go func() { waitRadioQuiet(400 * time.Millisecond); done <- time.Since(begin) }()
	time.Sleep(210 * time.Millisecond)
	// starts and ends between two looks
	recordMQTTMessage("host/json", []byte(`{"DMR":{"source":"network","action":"start","slot":2,"src_id":7241465,"dst_id":6,"group":"yes","src_info":"PU2PNY"}}`))
	recordMQTTMessage("host/json", []byte(`{"DMR":{"action":"end","slot":2,"duration":1}}`))
	if d := <-done; d < 600*time.Millisecond {
		t.Fatalf("esperou só %v", d)
	}
}

func TestR20BufferLeavesStoppedRadioAlone(t *testing.T) {
	authEnv(t)
	old := nxHostOn
	nxHostOn = func() bool { return false }
	defer func() { nxHostOn = old }()
	c := loadConfig()
	c.Protocol, c.DMRJitter = "DMR", 360
	if err := saveConfig(c); err != nil {
		t.Fatal(err)
	}
	applyDMRBuffer()
	if j := loadConfig().DMRJitter; j != 360 {
		t.Fatalf("mudou para %d com o rádio desligado", j)
	}
}
