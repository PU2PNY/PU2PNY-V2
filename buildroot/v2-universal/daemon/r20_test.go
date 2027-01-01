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
	oldA := lossApply
	n := make(chan bool, 9)
	lossApply = func() { n <- true }
	defer func() { lossApply = oldA }()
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
	if i < 0 || j < i || !strings.HasSuffix(all, `t1.txt="PU2PNY-V2 "`) {
		t.Fatal(all)
	}
}

func TestR20BufferNeverRestartsRadio(t *testing.T) {
	authEnv(t)
	c := loadConfig()
	c.Protocol, c.DMRJitter = "DMR", 360
	if err := saveConfig(c); err != nil {
		t.Fatal(err)
	}
	cl := &sseClient{live: make(chan []byte, 1), meter: make(chan []byte, 1), restart: make(chan []byte, 1)}
	sseMu.Lock()
	sseClients[cl] = struct{}{}
	sseMu.Unlock()
	defer func() { sseMu.Lock(); delete(sseClients, cl); sseMu.Unlock() }()
	applyDMRBuffer()
	if j := loadConfig().DMRJitter; j != 600 {
		t.Fatalf("proteção %d", j)
	}
	if len(cl.restart) != 0 { // restartRadio always announces itself here
		t.Fatal("reiniciou o rádio")
	}
}

func realAudio(t *testing.T) {
	old := timeAudioDir
	timeAudioDir = "../rootfs-overlay/etc/pu2pny/audio/dstar"
	t.Cleanup(func() { timeAudioDir = old })
}

func TestR20EveryHourHasRecording(t *testing.T) {
	realAudio(t)
	for _, l := range voiceLangs {
		for h := 0; h < 24; h++ {
			if f, err := timeFrames(timeAudioLang(l), h); err != nil || len(f) < 40 || len(f) > 260 {
				t.Errorf("%s %dh: %d quadros, %v", l, h, len(f), err)
			}
		}
	}
	if w := strings.Join(hourWords("pt_PT", 15), " "); w != "Sao quinze horas" {
		t.Error(w)
	}
}

func TestR20VoiceFilesExistForEveryChoice(t *testing.T) {
	authEnv(t)
	ext := map[string]string{"dmr": "ambe", "p25": "imbe", "nxdn": "nxdn", "m17": "m17"}
	for _, l := range voiceLangs {
		_ = writeSetupState("voice.json", []byte(`{"lang":"`+l+`"}`))
		for mode, e := range ext {
			for _, x := range []string{e, "indx"} {
				if _, err := os.Stat("../rootfs-overlay/etc/pu2pny/audio/" + mode + "/" + voiceLangCode(mode) + "." + x); err != nil {
					t.Error(err)
				}
			}
		}
		if voiceLangCode("dstar") == "" {
			t.Error("dstar sem nome para " + l)
		}
	}
}

func TestR20VoiceOptions(t *testing.T) {
	c := authEnv(t)("192.168.0.10")
	code, b := c.do("GET", "/api/voice", "")
	if code != 200 || b["hour"] != true || b["morse"] != true || b["lang"] != "" {
		t.Fatalf("%d %v", code, b)
	}
	if code, b = c.do("POST", "/api/voice", `{"hour":false,"morse":false,"lang":"en_US"}`); code != 200 || b["hour"] != false || b["morse"] != false || b["lang"] != "en_US" {
		t.Fatalf("%d %v", code, b)
	}
	if ini := renderMMDVMHostINI(loadConfig()); !strings.Contains(ini, "[CW Id]\nEnable=0\n") || strings.Contains(ini, "%!") {
		t.Fatal(ini)
	}
	if code, _ = c.do("POST", "/api/voice", `{"lang":"../x"}`); code != 400 {
		t.Fatal(code)
	}
	if code, _ = c.do("POST", "/api/voice", `{"action":"test"}`); code != 409 {
		t.Fatal(code)
	}
}

func TestR20PortugueseReachesDStarGateway(t *testing.T) {
	authEnv(t)
	realAudio(t)
	syncDStarAudioIntoHosts()
	pt, _ := os.ReadFile(filepath.Join(timeAudioDir, "pt_PT.ambe"))
	if got, _ := os.ReadFile(filepath.Join(hostsDataDir(), "en_GB.ambe")); len(pt) == 0 || string(got) != string(pt) {
		t.Fatal("o aviso em português não foi entregue")
	}
	_ = writeSetupState("voice.json", []byte(`{"lang":"en_GB"}`))
	syncDStarAudioIntoHosts()
	if got, _ := os.ReadFile(filepath.Join(hostsDataDir(), "en_GB.ambe")); string(got) == string(pt) {
		t.Fatal("o inglês não voltou")
	}
}

func TestR20OwnTimeStaysOutOfHistory(t *testing.T) {
	authEnv(t)
	r20Reset()
	defer r20Reset()
	c := loadConfig()
	c.Callsign = "PU2PNY"
	if err := saveConfig(c); err != nil {
		t.Fatal(err)
	}
	start := []byte(`{"D-Star":{"source":"network","action":"start","src_callsign":"PU2PNY","src_ext":"HORA","dst_callsign":"CQCQCQ","reflector":""}}`)
	hourSpeaking.Store(time.Now().Unix() + 5)
	recordMQTTMessage("host/json", start)
	recordMQTTMessage("host/json", []byte(`{"D-Star":{"action":"end","duration":2,"loss":0}}`))
	liveMu.Lock()
	n, a := len(liveHistory), liveActive
	liveMu.Unlock()
	if n != 0 || a != nil {
		t.Fatalf("%d %+v", n, a)
	}
	hourSpeaking.Store(0)
	recordMQTTMessage("host/json", start)
	if !callActive() {
		t.Fatal("escondeu uma chamada de verdade")
	}
}

// Laboratory only: speaks to a real dstargateway (see docs/V2-UNIVERSAL-R20.md).
func TestR20LabSpeak(t *testing.T) {
	if os.Getenv("PU2PNY_LAB") == "" {
		t.Skip()
	}
	realAudio(t)
	c := defaultConfig()
	c.Callsign = "PU2PNY"
	if err := speakTimeDStar(c, "pt_PT", 15); err != nil {
		t.Fatal(err)
	}
}

func TestR20TimezoneReallyApplies(t *testing.T) {
	old := timezoneFile
	timezoneFile = filepath.Join(t.TempDir(), "tz")
	defer func() { timezoneFile = old }()
	if _, ok := localNow(); ok || saveTimezone("Marte/Cratera") || saveTimezone("../x") {
		t.Fatal("aceitou fuso inexistente")
	}
	if !saveTimezone("America/Sao_Paulo") {
		t.Fatal("não salvou")
	}
	now, ok := localNow()
	if _, off := now.Zone(); !ok || off != -3*3600 {
		t.Fatalf("deslocamento %d", off)
	}
}
