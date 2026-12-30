package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"
)

// How long the screen stays lit with nobody talking. It is a matter of light only: the
// drawing program goes on working, so a call finds the right page ready.
//   - Nextion: dim=0. The drawing program itself sends the brightness when a call starts.
//   - OLED: display off/on commands of the SSD1306 and SH1106.
// While dark, the hotspot does not answer the periodic questions of the drawing program,
// because each answer redraws the idle page and lights it.

var (
	screenMu     sync.Mutex
	screenDark   bool
	screenLast   = time.Now()
	screenSentAt time.Time
	screenSend   = screenLight // replaced in tests
)

const screenMaxMin = 24 * 60 // longest time the person can choose

const screenMinSec = 10

func validScreenSeconds(s int) bool { return s >= screenMinSec && s <= screenMaxMin*60 }

func (d DisplayConfig) screenFor() time.Duration {
	if d.ScreenOnSec > 0 {
		return time.Duration(d.ScreenOnSec) * time.Second
	}
	return time.Duration(d.ScreenOnMin) * time.Minute
}

// setScreenSeconds keeps whole minutes in the old field, which every version understands.
func (d *DisplayConfig) setScreenSeconds(s int) {
	d.ScreenOnMin, d.ScreenOnSec = (s+59)/60, 0
	if s%60 != 0 {
		d.ScreenOnSec = s
	}
}

func validScreenTime(m int) bool { return m >= 0 && m <= screenMaxMin } // 0 = always lit

func screenTimeText(sec int) string {
	if sec%60 != 0 {
		return fmt.Sprintf("A tela apaga após %d segundos sem conversa.", sec)
	}
	m := sec / 60
	switch {
	case m == 0:
		return "A tela fica sempre ligada."
	case m == 1:
		return "A tela apaga após 1 minuto sem conversa."
	case m == 60:
		return "A tela apaga após 1 hora sem conversa."
	case m%60 == 0:
		return fmt.Sprintf("A tela apaga após %d horas sem conversa.", m/60)
	}
	return fmt.Sprintf("A tela apaga após %d minutos sem conversa.", m)
}

const screenResend = 30 * time.Second // the drawing program may have lit it (Morse, spoken time)

func hasNextion(d DisplayConfig) bool { return d.Type == "nextion" }
func hasOLED(d DisplayConfig) bool    { return d.Type == "oled" || (d.Type == "nextion" && d.DualOLED) }

func screenLight(d DisplayConfig, on bool) {
	if hasNextion(d) {
		cmd := "dim=0"
		if on {
			cmd = "dim=" + strconv.Itoa(max(d.IdleBrightness, 5))
		}
		if d.Connection == "modem" || d.Port == "modem" {
			nxSend(nextionFrame(cmd))
		} else if f, err := os.OpenFile("/run/2pny-nextiondriver/ttyNextionDriver", os.O_WRONLY, 0); err == nil {
			_, _ = f.Write(nextionFrame(cmd))
			f.Close()
		}
	}
	if hasOLED(d) {
		code := "0xAE"
		if on {
			code = "0xAF"
		}
		for _, addr := range []string{"0x3c", "0x3d"} {
			if _, err := run(3*time.Second, "i2cset", "-y", "1", addr, "0x00", code); err == nil {
				break
			}
		}
	}
}

func screenIsDark() bool {
	screenMu.Lock()
	defer screenMu.Unlock()
	return screenDark
}

// screenWake restarts the count and lights the screen if it was dark. It never blocks who
// calls it: the message handler does when a call starts.
func screenWake() {
	screenMu.Lock()
	screenLast = time.Now()
	was := screenDark
	screenDark = false
	screenMu.Unlock()
	if !was {
		return
	}
	d := loadDisplayConfig()
	goAside(func() {
		// In a call the Nextion receives the full brightness from the drawing program.
		if !callActive() || hasOLED(d) {
			screenSend(d, true)
		}
		publishDisplayInfoMQTT()
	})
}

// screenStep decides once; superviseScreen calls it every few seconds.
func screenStep(now time.Time) {
	d := loadDisplayConfig()
	if d.screenFor() == 0 || (!hasNextion(d) && !hasOLED(d)) {
		if screenIsDark() {
			screenWake()
		}
		return
	}
	busy := callActive() || radioBusy.Load() > 0
	screenMu.Lock()
	if busy {
		screenLast = now
	}
	send := false
	if now.Sub(screenLast) >= d.screenFor() {
		if send = !screenDark || now.Sub(screenSentAt) >= screenResend; send {
			screenDark, screenSentAt = true, now
		}
	}
	screenMu.Unlock()
	if send {
		screenSend(d, false)
	}
}

func superviseScreen() {
	var next time.Time
	var wait time.Duration
	for {
		every := 5 * time.Second
		if loadDisplayConfig().ScreenOnSec > 0 {
			every = 2 * time.Second
		}
		time.Sleep(every)
		screenStep(time.Now())
		keepScreenPrograms(&next, &wait)
	}
}

// screenTimeHandler saves the time without restarting the radio.
func screenTimeHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	var in struct {
		Minutes *int `json:"minutes"`
		Seconds *int `json:"seconds"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&in) != nil || (in.Minutes != nil && !validScreenTime(*in.Minutes)) ||
		(in.Seconds != nil && *in.Seconds != 0 && !validScreenSeconds(*in.Seconds)) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "escolha um tempo de 10 segundos a 24 horas, ou sempre ligada"})
		return
	}
	d := loadDisplayConfig()
	msg := "Tela ligada."
	if in.Minutes != nil && in.Seconds == nil {
		s := *in.Minutes * 60
		in.Seconds = &s
	}
	if in.Seconds != nil {
		d.setScreenSeconds(*in.Seconds)
		b, err := json.MarshalIndent(d, "", "  ")
		if err != nil || writeSetupState("display.json", b) != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "não foi possível salvar"})
			return
		}
		msg = screenTimeText(*in.Seconds)
	}
	screenWake()
	writeJSON(w, 200, map[string]any{"ok": true, "screen_on_min": d.ScreenOnMin, "screen_on_sec": d.ScreenOnSec, "message": msg})
}
