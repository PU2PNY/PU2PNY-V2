package main

import (
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The MMDVM board sometimes misses a command right after a change of mode. MMDVM-Host then
// ends, and before R35 nothing started it again.

var (
	radioScript = "/usr/local/sbin/pu2pny-radio"
	radioHostUp = func() bool {
		procMu.Lock()
		procNames = nil // the answer must be of now
		procMu.Unlock()
		return procAlive("MMDVM-Host")
	}
	radioHostLog = "/var/log/mmdvmhost.log"
	radioTick    = time.Second
	modemMu      sync.Mutex  // who may use the serial port: the radio, or the question about the board
	radioOff     atomic.Bool // turned off by the person
	radioAsked   atomic.Bool // the radio was started at least once
)

const radioTries = 3

// bringRadioUp restarts the radio and only answers true when the board accepted everything.
func bringRadioUp() bool {
	modemMu.Lock()
	defer modemMu.Unlock()
	if _, err := os.Stat(radioScript); err != nil {
		return false // not on a hotspot (tests, computer)
	}
	radioOff.Store(false)
	radioAsked.Store(true)
	began := time.Now()
	_, _ = run(35*time.Second, radioScript, "restart")
	for try := 1; ; try++ {
		if radioStays() {
			if try > 1 {
				netLog("rádio ligado na tentativa %d", try)
				_, _ = run(20*time.Second, radioScript, "display") // it had started without the board
			}
			kind := "OK"
			if time.Since(began) > 25*time.Second {
				kind = "LENTO"
			}
			note(kind, "rádio ligado em %.0fs", time.Since(began).Seconds())
			return true
		}
		netLog("a placa MMDVM não aceitou ligar (tentativa %d): %s", try, radioLastError())
		if try == radioTries {
			return false
		}
		reviveModem()
		time.Sleep(2 * radioTick)
		_, _ = run(10*time.Second, radioScript, "host")
	}
}

// radioStays waits for the board to answer and to accept its settings.
func radioStays() bool {
	good := 0
	for i := 0; i < 16; i++ {
		time.Sleep(radioTick)
		if !radioHostUp() {
			return false
		}
		if strings.Contains(readFile(radioHostLog), "MMDVM protocol version:") {
			if good++; good >= 2 {
				return true
			}
		}
	}
	return true // slow, but running
}

func radioLastError() string {
	last := "sem detalhes"
	for _, line := range strings.Split(readFile(radioHostLog), "\n") {
		if strings.HasPrefix(line, "E:") {
			last = strings.TrimSpace(line)
		}
	}
	return last
}

// superviseRadio starts MMDVM-Host again when it ended by itself.
func superviseRadio() {
	waits := []time.Duration{10 * time.Second, 30 * time.Second, time.Minute, 5 * time.Minute}
	n, down, next := 0, 0, time.Time{}
	for {
		time.Sleep(5 * time.Second)
		if !radioAsked.Load() || radioOff.Load() || radioBusy.Load() > 0 || loadConfig().Callsign == "" {
			down = 0
			continue
		}
		if procAlive("MMDVM-Host") {
			if down = 0; time.Now().After(next.Add(time.Minute)) {
				n = 0
			}
			continue
		}
		if down++; down < 2 || time.Now().Before(next) || !modemMu.TryLock() {
			continue
		}
		if radioOff.Load() || radioBusy.Load() > 0 {
			modemMu.Unlock()
			continue
		}
		why := radioLastError()
		reviveModem()
		_, _ = run(10*time.Second, radioScript, "host")
		up := radioStays()
		if up {
			_, _ = run(20*time.Second, radioScript, "display")
		}
		modemMu.Unlock()
		if up {
			netLog("o rádio tinha parado e foi religado: %s", why)
			screenAfterRadio()
			linkChanged()
		} else if n == 0 {
			netLog("o rádio parou e a placa não respondeu: %s", why)
		}
		next = time.Now().Add(waits[min(n, len(waits)-1)])
		n++
	}
}
