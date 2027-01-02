package main

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestScreenSettingsStay(t *testing.T) {
	authEnv(t)
	d := defaultDisplayConfig()
	d.Type, d.ScreenType, d.Enabled, d.Layout, d.Brightness, d.IdleBrightness = "nextion", "nextion", true, 2, 90, 20
	if err := saveDisplayConfig(d); err != nil {
		t.Fatal(err)
	}
	if g := loadDisplayConfig(); g.Layout != 2 || g.Brightness != 90 || g.IdleBrightness != 90 {
		t.Fatalf("%+v", g)
	}
	if ini := readFile(filepath.Join(mmdvmDir, "MMDVM-Display.ini")); !strings.Contains(ini, "\nBrightness=90\nIdleBrightness=90\n") {
		t.Fatal(ini)
	}
	// The protection of the DMR voice does not touch a value chosen by the owner.
	c := loadConfig()
	c.Protocol, c.DMRJitter = "DMR", 240
	_ = saveConfig(c)
	if applyDMRBuffer(); loadConfig().DMRJitter != 240 {
		t.Fatal("trocou a proteção que a pessoa escolheu")
	}
}

func TestScreenSeconds(t *testing.T) {
	cl := authEnv(t)("192.168.0.10")
	d := defaultDisplayConfig()
	d.Type, d.ScreenType = "nextion", "nextion"
	_ = saveDisplayConfig(d)
	for _, bad := range []string{"9", "-1", "86401", "1.5", `"30"`} {
		if code, _ := cl.do("POST", "/api/display/screen-on", `{"seconds":`+bad+`}`); code != 400 {
			t.Fatal(bad, code)
		}
	}
	for s, want := range map[int]string{0: "sempre ligada", 10: "10 segundos ", 60: "1 minuto ", 90: "90 segundos ", 3600: "1 hora ", 86400: "24 horas "} {
		code, b := cl.do("POST", "/api/display/screen-on", fmt.Sprintf(`{"seconds":%d}`, s))
		if code != 200 || loadDisplayConfig().screenFor() != time.Duration(s)*time.Second || !strings.Contains(fmt.Sprint(b["message"]), want) {
			t.Fatal(s, code, b)
		}
	}
	cl.do("POST", "/api/display/screen-on", `{"seconds":30}`)
	if loadDisplayConfig().ScreenOnMin != 1 {
		t.Fatal("a versão anterior entenderia sempre ligada")
	}
	aside.Wait() // what the requests above left running uses the old one
	os1 := screenSend
	screenSend = func(DisplayConfig, bool) {}
	defer func() { screenWake(); aside.Wait(); screenSend = os1 }()
	screenWake()
	now := time.Now()
	if screenStep(now.Add(25 * time.Second)); screenIsDark() {
		t.Fatal("apagou cedo")
	}
	if screenStep(now.Add(32 * time.Second)); !screenIsDark() {
		t.Fatal("não apagou")
	}
	cl.do("POST", "/api/display/screen-on", `{"minutes":10}`)
	if loadDisplayConfig().screenFor() != 10*time.Minute {
		t.Fatal("o tempo em segundos ficou por cima")
	}
}

// With the official drawing program (PU2PNY_DISPLAY_BIN) and a simulated Nextion: a page
// loaded again comes empty, exactly as in the real screen.
func TestScreenComesBackComplete(t *testing.T) {
	bin := os.Getenv("PU2PNY_DISPLAY_BIN")
	if bin == "" {
		t.Skip("sem o MMDVM-Display")
	}
	authEnv(t)
	oh := nxHostOn
	nxHostOn = func() bool { return true }
	defer func() { nxHostOn = oh }()
	c := loadConfig()
	c.Callsign, c.DMRID, c.RXHz, c.TXHz = "PU2PNY", "7241465", 439125000, 439125000
	_ = saveConfig(c)
	if err := writeAllRadioConfigs(c); err != nil {
		t.Fatal(err)
	}
	d := defaultDisplayConfig()
	d.Type, d.ScreenType, d.Enabled, d.Layout, d.Brightness = "nextion", "nextion", true, 2, 90
	_ = saveDisplayConfig(d)
	start := func(name string, a ...string) *exec.Cmd {
		x := exec.Command(name, a...)
		if err := x.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = x.Process.Kill(); _ = x.Wait() })
		return x
	}
	start("mosquitto", "-p", "1883")
	time.Sleep(time.Second)
	sub := exec.Command("mosquitto_sub", "-t", "host/display-in", "-F", "%x")
	out, _ := sub.StdoutPipe()
	_ = sub.Start()
	defer sub.Process.Kill()
	var mu sync.Mutex
	field := map[string]string{}
	go func() {
		buf := ""
		for sc := bufio.NewScanner(out); sc.Scan(); {
			b, _ := hex.DecodeString(sc.Text())
			buf += string(b)
			for {
				i := strings.Index(buf, "\xff\xff\xff")
				if i < 0 {
					break
				}
				cmd := buf[:i]
				buf = buf[i+3:]
				if os.Getenv("DEBUG") != "" {
					fmt.Println(time.Now().Format("05.000"), cmd)
				}
				mu.Lock()
				if strings.HasPrefix(cmd, "page ") {
					dim := field["dim"]
					field = map[string]string{"dim": dim}
				} else if k, v, ok := strings.Cut(cmd, "="); ok {
					field[strings.TrimSuffix(k, ".txt")] = strings.Trim(v, `"`)
				}
				mu.Unlock()
			}
		}
	}()
	see := func() string {
		mu.Lock()
		defer mu.Unlock()
		return fmt.Sprintf("%s|%s|%s|dim %s", field["t0"], field["t1"], field["t30"], field["dim"])
	}
	go startMQTTLiveSubscriber()
	time.Sleep(700 * time.Millisecond)
	start(bin, filepath.Join(mmdvmDir, "MMDVM-Display.ini"))
	const full = "PU2PNY/7241465|MMDVM IDLE|439.1250 MHz|dim 90"
	calm := func(what string) { // complete, and still complete with the queue empty
		until(t, what, func() bool {
			if see() != full {
				return false
			}
			time.Sleep(2500 * time.Millisecond)
			return see() == full
		})
	}
	redrawIdle()
	calm("primeira página")
	nxSend(nextionFrame("page MMDVM")) // what the search for the screen does
	time.Sleep(3 * time.Second)
	t.Log("sem a correção, depois da busca:", see())
	if see() == full {
		t.Fatal("o defeito não foi reproduzido")
	}
	redrawIdle()
	calm("voltar completa")
	t.Log("com a correção:", see())
}
