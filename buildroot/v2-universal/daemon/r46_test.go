package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeRadio answers like MMDVM-Host: real messages, through the same door, with a BER that
// depends on the distance to the right offset.
func fakeRadio(t *testing.T, ber func(off int) float64) (restarts *atomic.Int32) {
	t.Helper()
	setupTestEnv(t)
	oldHost, oldRestart := tuneHost, tuneRestart
	oldA, oldB, oldC := tuneFirstWait, tuneWait, tuneTalkWait
	tuneFirstWait, tuneWait, tuneTalkWait = 300*time.Millisecond, 300*time.Millisecond, 300*time.Millisecond
	restarts = new(atomic.Int32)
	tuneRestart = func() { restarts.Add(1) }
	tuneHost = func(c Config) bool {
		time.Sleep(15 * time.Millisecond) // the previous MMDVM-Host has ended by then
		if v := ber(c.RXOffset); v >= 0 && v < 20 {
			go func() {
				time.Sleep(10 * time.Millisecond)
				recordMQTTMessage("host/json", []byte(`{"DMR":{"source":"rf","action":"start","slot":2,"src_id":7241465,"dst_id":9,"group":"yes","src_info":"PU2PNY"}}`))
				for i := 0; i < 3; i++ {
					recordMQTTMessage("host/json", []byte(fmt.Sprintf(`{"BER":{"mode":"DMR","slot":2,"value":%f}}`, v)))
				}
				recordMQTTMessage("host/json", []byte(fmt.Sprintf(`{"DMR":{"action":"end","slot":2,"duration":3.5,"ber":%f}}`, v)))
			}()
		}
		return true
	}
	reset := func() {
		autoBERMu.Lock()
		autoBERCache = nil
		autoBERMu.Unlock()
		tuneMu.Lock()
		tuneNow, tuneUndo = tuneState{}, nil
		tuneMu.Unlock()
		liveMu.Lock()
		liveActive, liveHistory = nil, nil
		liveMu.Unlock()
	}
	reset()
	t.Cleanup(func() {
		tuneAbort()
		waitTune(t)
		tuneHost, tuneRestart = oldHost, oldRestart
		tuneFirstWait, tuneWait, tuneTalkWait = oldA, oldB, oldC
		reset()
	})
	return restarts
}

func tuneConfig(t *testing.T, rx, tx int) {
	t.Helper()
	c := defaultConfig()
	c.Callsign, c.DMRID, c.Protocol = "PU2PNY", "7241465", "DMR"
	c.RXHz, c.TXHz, c.RXOffset, c.TXOffset = 433125000, 433125000, rx, tx
	if err := saveConfig(c); err != nil {
		t.Fatal(err)
	}
}

func waitTune(t *testing.T) tuneState {
	t.Helper()
	for i := 0; i < 6000; i++ {
		if s := tuneSnapshot(); !s.Active {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the tuning did not end")
	return tuneState{}
}

// bowl is flat near the right offset, rises on both sides and then nothing is decoded.
func bowl(center, flat, limit int) func(int) float64 {
	return func(off int) float64 {
		d := abs(off - center)
		if d > limit {
			return -1
		}
		return math.Max(0, float64(d-flat)) / 60
	}
}

func TestR46TuneFindsTheOffsetAndKeepsIt(t *testing.T) {
	for _, center := range []int{0, 30, -120, 250, -370, 480, 700, -900, 1100} {
		for _, flat := range []int{0, 80, 160} {
			t.Run(fmt.Sprintf("%d/%d", center, flat), func(t *testing.T) {
				restarts := fakeRadio(t, bowl(center, flat, 500))
				tuneConfig(t, 0, 40)
				if msg := startTune(); msg != "" {
					t.Fatal(msg)
				}
				s := waitTune(t)
				c := loadConfig()
				if s.Phase != "done" || abs(c.RXOffset-center) > max(60, flat+10) {
					t.Fatalf("right offset %d: got %d, %+v", center, c.RXOffset, s)
				}
				if c.TXOffset != c.RXOffset+40 {
					t.Fatalf("the transmission must move together: rx %d tx %d", c.RXOffset, c.TXOffset)
				}
				if s.Test > tuneMax || restarts.Load() != 1 || radioBusy.Load() != 0 {
					t.Fatalf("tests %d restarts %d busy %d", s.Test, restarts.Load(), radioBusy.Load())
				}
				ini, _ := os.ReadFile(filepath.Join(mmdvmDir, "MMDVM-Host.ini"))
				if !strings.Contains(string(ini), fmt.Sprintf("RXOffset=%d\n", c.RXOffset)) {
					t.Fatal("MMDVM-Host.ini does not have the offset found")
				}
				if c.RXOffset != 0 {
					if msg := undoTune(); msg != "" {
						t.Fatal(msg)
					}
					if c = loadConfig(); c.RXOffset != 0 || c.TXOffset != 40 {
						t.Fatalf("undo: rx %d tx %d", c.RXOffset, c.TXOffset)
					}
				}
			})
		}
	}
}

func TestR46TuneGuidesAndChangesNothing(t *testing.T) {
	check := func(want string) {
		t.Helper()
		s, c := waitTune(t), loadConfig()
		if s.Reason != want || c.RXOffset != 150 || c.TXOffset != 150 || s.CanUndo {
			t.Fatalf("want %s: %+v rx %d tx %d", want, s, c.RXOffset, c.TXOffset)
		}
	}
	t.Run("silent", func(t *testing.T) {
		fakeRadio(t, func(int) float64 { return -1 })
		tuneConfig(t, 150, 150)
		startTune()
		check("silent")
	})
	t.Run("already the best", func(t *testing.T) {
		fakeRadio(t, bowl(150, 0, 500))
		tuneConfig(t, 150, 150)
		startTune()
		check("kept")
	})
	t.Run("stopped talking", func(t *testing.T) {
		n := 0
		fakeRadio(t, func(int) float64 {
			if n++; n > 2 {
				return -1
			}
			return float64(6 - 2*n)
		})
		tuneConfig(t, 150, 150)
		startTune()
		check("lost")
	})
	t.Run("not allowed", func(t *testing.T) {
		fakeRadio(t, func(int) float64 {
			go func() {
				time.Sleep(10 * time.Millisecond)
				recordMQTTMessage("host/json", []byte(`{"DMR":{"source":"rf","action":"rejected","slot":2,"src_id":1234567,"dst_id":9,"group":"yes","src_info":"XX0XX"}}`))
			}()
			return -1
		})
		tuneConfig(t, 150, 150)
		startTune()
		check("rejected")
	})
	t.Run("cancel", func(t *testing.T) {
		restarts := fakeRadio(t, func(int) float64 { return -1 })
		tuneFirstWait = time.Minute
		tuneConfig(t, 150, 150)
		startTune()
		if startTune() == "" {
			t.Fatal("two at the same time")
		}
		for tuneSnapshot().Phase != "talk" {
			time.Sleep(time.Millisecond)
		}
		// turning off by radio is a command: the test voice must not be one
		recordMQTTMessage("host/json", []byte(`{"DMR":{"source":"rf","action":"start","slot":2,"src_id":7241465,"dst_id":9999999,"group":"yes","src_info":"PU2PNY"}}`))
		time.Sleep(30 * time.Millisecond)
		if radioOff.Load() {
			t.Fatal("the test voice turned the radio off")
		}
		cancelTune()
		cancelTune()
		check("cancelled")
		if restarts.Load() != 1 {
			t.Fatal("the radio must come back after a cancel")
		}
	})
	t.Run("another restart", func(t *testing.T) {
		restarts := fakeRadio(t, func(int) float64 { return -1 })
		tuneFirstWait = time.Minute
		tuneConfig(t, 150, 150)
		startTune()
		tuneAbort() // what restartRadio does
		check("cancelled")
		if restarts.Load() != 0 {
			t.Fatal("whoever asked for the other restart does it")
		}
	})
	t.Run("narrow", func(t *testing.T) { // both sides deaf, and the person still talking
		fakeRadio(t, bowl(150, 0, 90))
		tuneConfig(t, 150, 150)
		startTune()
		check("kept")
	})
}

func TestR46TuneModesAndSatellite(t *testing.T) {
	fakeRadio(t, bowl(-300, 0, 800))
	tuneConfig(t, 0, 0)
	c := loadConfig()
	c.RXHz, c.TXHz = 438000100, 438000100 // the board refuses 438.000 and below
	_ = saveConfig(c)
	startTune()
	waitTune(t)
	if c = loadConfig(); inSatellite(c) {
		t.Fatalf("went into the satellite segment: %d", c.RXOffset)
	}
	c.Protocol = "POCSAG"
	_ = saveConfig(c)
	if startTune() == "" {
		t.Fatal("POCSAG has no voice to measure")
	}
}

func TestR46ZeroBERIsGood(t *testing.T) {
	fakeRadio(t, func(int) float64 { return -1 })
	tuneConfig(t, 0, 0)
	for i := 0; i < 3; i++ {
		recordMQTTMessage("host/json", []byte(`{"DMR":{"source":"rf","action":"start","slot":2,"src_id":7241465,"dst_id":9,"group":"yes","src_info":"PU2PNY"}}`))
		recordMQTTMessage("host/json", []byte(`{"DMR":{"action":"end","slot":2,"duration":3.5,"ber":0.0}}`))
	}
	time.Sleep(200 * time.Millisecond)
	if s := autoBERSnapshot(); s["status"] != "optimal" {
		t.Fatalf("%v %v", s["status"], s["message"])
	}
}
