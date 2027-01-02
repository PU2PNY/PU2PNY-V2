package main

import (
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// Guided tuning: the person presses the PTT and talks, the hotspot tries several offsets,
// reads the BER that MMDVM-Host measures in each one and keeps the best for good.
//
// The offset is only read when MMDVM-Host starts, so each test starts it again. The gateways
// and the screens stay off meanwhile: the test voice does not go to the server.

const (
	tuneBad   = 100.0 // the radio was not decoded with this offset
	tuneTie   = 0.1   // smaller differences are noise
	tuneMax   = 16    // tests
	tuneReads = 3     // MMDVM-Host sends one reading per second of voice
)

var (
	tuneFirstWait = 30 * time.Second
	tuneWait      = 15 * time.Second
	tuneTalkWait  = 12 * time.Second
	tuneHost      = tuneStartHost
	tuneRestart   = restartRadio
)

// Phases: preparing, talk, hearing, again (too short), saving, done, failed.
// Reasons of failed: silent, rejected, lost, radio, save, cancelled. Of done: improved, kept.
type tuneState struct {
	Active  bool    `json:"active"`
	Phase   string  `json:"phase"`
	Reason  string  `json:"reason,omitempty"`
	Test    int     `json:"test"`
	Reads   int     `json:"reads"`
	Wide    bool    `json:"wide"` // not heard yet: looking further away
	Before  float64 `json:"before"`
	After   float64 `json:"after"`
	From    int     `json:"from"`
	To      int     `json:"to"`
	CanUndo bool    `json:"can_undo"`
}

type tuneEvent struct {
	kind string // start, ber, end, rejected
	ber  float64
	dur  float64
}

var (
	tuneMu       sync.Mutex
	tuneNow      tuneState
	tuneStop     chan struct{} // closed to cancel
	tuneStopping bool          // already closed
	tuneDone     chan struct{} // closed when the tests have ended
	tuneEvents   = make(chan tuneEvent, 32)
	tuneUndo     *[2]int // offsets before the last tuning
)

func tuneActive() bool { tuneMu.Lock(); defer tuneMu.Unlock(); return tuneStop != nil }

func tuneSnapshot() tuneState {
	tuneMu.Lock()
	defer tuneMu.Unlock()
	s := tuneNow
	s.CanUndo = tuneUndo != nil
	return s
}

func tuneSet(f func(*tuneState)) { tuneMu.Lock(); f(&tuneNow); tuneMu.Unlock() }

// tuneHear receives what the radio side heard. It never waits.
func tuneHear(kind string, ber, dur float64) {
	if !tuneActive() {
		return
	}
	select {
	case tuneEvents <- tuneEvent{kind, ber, dur}:
	default:
	}
}

// tuneAbort cancels the tests and waits for them to end. Whoever calls it restarts the radio.
func tuneAbort() {
	tuneMu.Lock()
	stop, done, stopping := tuneStop, tuneDone, tuneStopping
	tuneStop = nil
	tuneMu.Unlock()
	if stop != nil && !stopping {
		close(stop)
	}
	if done != nil {
		<-done
	}
}

// cancelTune is the Cancel of the person: the radio goes back to the saved offset.
func cancelTune() {
	tuneMu.Lock()
	defer tuneMu.Unlock()
	if tuneStop != nil && !tuneStopping {
		tuneStopping = true
		close(tuneStop)
	}
}

func tuneStartHost(c Config) bool {
	modemMu.Lock()
	defer modemMu.Unlock()
	if writeFileAtomicSync(filepath.Join(mmdvmDir, "MMDVM-Host.ini"), []byte(renderMMDVMHostINI(c)), 0o644) != nil {
		return false
	}
	for try := 0; try < 2; try++ {
		if try > 0 {
			reviveModem()
			time.Sleep(2 * radioTick)
		}
		_, _ = run(20*time.Second, radioScript, "stop")
		_, _ = run(10*time.Second, radioScript, "host")
		if radioStays() {
			return true
		}
	}
	return false
}

type tuner struct {
	cfg    Config
	stop   chan struct{}
	ber    map[int]float64
	tests  int
	heard  bool
	silent int    // tests in a row without hearing the radio
	end    string // why the tests cannot go on
}

func (t *tuner) at(off int) Config {
	c := t.cfg
	c.RXOffset, c.TXOffset = off, t.cfg.TXOffset+off-t.cfg.RXOffset
	return c
}

// measure answers the BER with this offset, or tuneBad when the radio was not decoded.
func (t *tuner) measure(off int) float64 {
	if v, ok := t.ber[off]; ok || t.end != "" {
		if !ok {
			return tuneBad
		}
		return v
	}
	if t.tests >= tuneMax {
		t.end = "limit"
		return tuneBad
	}
	c := t.at(off)
	if c.RXOffset < -10000 || c.RXOffset > 10000 || c.TXOffset < -10000 || c.TXOffset > 10000 || inSatellite(c) && !inSatellite(t.cfg) {
		t.ber[off] = tuneBad // the board would refuse it
		return tuneBad
	}
	t.tests++
	tuneSet(func(s *tuneState) { s.Phase, s.Test, s.Reads = "preparing", t.tests, 0 })
	if !tuneHost(c) {
		t.end = "radio"
	}
	select {
	case <-t.stop:
		t.end = "cancelled"
	default:
	}
	if t.end != "" {
		return tuneBad
	}
	v := t.listen()
	if t.end != "" {
		return tuneBad
	}
	t.ber[off] = v
	if v < tuneBad {
		t.heard, t.silent = true, 0
	} else if t.silent++; t.heard && t.silent >= 2 {
		// Two bad offsets, or nobody is pressing the PTT? The best one so far tells.
		t.silent = 0
		t.tests++
		tuneSet(func(s *tuneState) { s.Phase, s.Test, s.Reads = "preparing", t.tests, 0 })
		if !tuneHost(t.at(t.best())) {
			t.end = "radio"
		} else if t.listen() == tuneBad {
			t.end = nonEmpty(t.end, "lost")
		}
	}
	return v
}

func (t *tuner) listen() float64 {
	for len(tuneEvents) > 0 { // what came from the previous test
		<-tuneEvents
	}
	tuneSet(func(s *tuneState) { s.Phase = "talk" })
	wait := tuneWait
	if t.tests == 1 {
		wait = tuneFirstWait
	}
	sum, n := 0.0, 0
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case <-t.stop:
			t.end = "cancelled"
			return tuneBad
		case <-timer.C:
			if n > 0 {
				return sum / float64(n)
			}
			return tuneBad
		case e := <-tuneEvents:
			switch e.kind {
			case "rejected":
				t.end = "rejected"
				return tuneBad
			case "start":
				tuneSet(func(s *tuneState) { s.Phase = "hearing" })
				timer.Reset(tuneTalkWait)
			case "ber":
				sum += e.ber
				n++
				tuneSet(func(s *tuneState) { s.Phase, s.Reads = "hearing", n })
				if n >= tuneReads {
					return sum / float64(n)
				}
			case "end":
				if n >= 2 {
					return sum / float64(n)
				}
				if e.dur >= 2 && e.ber >= 0 {
					return e.ber
				}
				sum, n = 0, 0
				tuneSet(func(s *tuneState) { s.Phase, s.Reads = "again", 0 })
				timer.Reset(tuneWait)
			}
		}
	}
}

// best is the tested offset with the lowest BER; in a tie, the one closer to the first offset.
func (t *tuner) best() int {
	best, v := t.cfg.RXOffset, tuneBad
	for off, b := range t.ber {
		if b < v || b == v && (abs(off-t.cfg.RXOffset) < abs(best-t.cfg.RXOffset) || abs(off-t.cfg.RXOffset) == abs(best-t.cfg.RXOffset) && off < best) {
			best, v = off, b
		}
	}
	return best
}

func abs(n int) int { return max(n, -n) }

// around walks from the best offset to each side while the BER does not rise.
func (t *tuner) around(step int) {
	for _, dir := range []int{step, -step} {
		for pos := t.best() + dir; t.end == ""; pos += dir {
			low := t.ber[t.best()]
			if t.measure(pos) > low+tuneTie {
				break
			}
		}
	}
}

// search leaves the results in t.ber and answers the offset to keep.
func (t *tuner) search() int {
	start := t.cfg.RXOffset
	if t.measure(start) == tuneBad {
		for _, d := range []int{300, -300, 600, -600, 900, -900, 1200, -1200} {
			if t.end != "" {
				return start
			}
			tuneSet(func(s *tuneState) { s.Wide = true })
			if t.measure(start+d) < tuneBad {
				break
			}
		}
		if !t.heard {
			t.end = nonEmpty(t.end, "silent")
			return start
		}
		tuneSet(func(s *tuneState) { s.Wide = false })
	}
	t.around(200)
	t.around(100)
	if t.ber[t.best()] > 0.5 {
		t.around(50)
	}
	best := t.best()
	if t.end != "" {
		return best
	}
	// Several offsets in a row are equally good: the middle one has the most room on both sides.
	mid := t.middle()
	if v := t.measure(mid); v <= t.ber[best]+2*tuneTie {
		return mid
	}
	return best
}

func (t *tuner) middle() int {
	offs := make([]int, 0, len(t.ber))
	for off := range t.ber {
		offs = append(offs, off)
	}
	sort.Ints(offs)
	best := t.best()
	i := sort.SearchInts(offs, best)
	lo, hi := i, i
	good := func(k int) bool { return t.ber[offs[k]] <= t.ber[best]+tuneTie }
	for lo > 0 && good(lo-1) {
		lo--
	}
	for hi < len(offs)-1 && good(hi+1) {
		hi++
	}
	return (offs[lo] + offs[hi]) / 20 * 10
}

// startTune begins the tests. The answer is an error to show, or empty.
func startTune() string {
	c := loadConfig()
	switch c.Protocol {
	case "DMR", "DSTAR", "YSF", "P25", "NXDN":
	default:
		return "O ajuste automático funciona com DMR, D-Star, C4FM, P25 ou NXDN ativo."
	}
	if c.Callsign == "" {
		return "salve seu indicativo antes de configurar o protocolo"
	}
	if radioOff.Load() {
		return "A placa MMDVM está desligada. Ligue em Expert e tente de novo."
	}
	if directHeld.Load() {
		return "Termine a chamada direta antes de ajustar."
	}
	tuneMu.Lock()
	defer tuneMu.Unlock()
	if tuneStop != nil || tuneNow.Active {
		return "O ajuste já está em andamento."
	}
	if radioBusy.Load() > 0 {
		return "O rádio está reiniciando. Espere alguns segundos e tente de novo."
	}
	t := &tuner{cfg: c, stop: make(chan struct{}), ber: map[int]float64{}}
	tuneStopping = false
	tuneStop, tuneDone = t.stop, make(chan struct{})
	tuneNow = tuneState{Active: true, Phase: "preparing", Test: 1, From: c.RXOffset, To: c.RXOffset}
	radioBusy.Add(1) // nobody else starts the radio, the gateways or the screens
	go t.run(tuneDone)
	return ""
}

func (t *tuner) run(done chan struct{}) {
	defer radioBusy.Add(-1)
	best := t.search()

	tuneMu.Lock()
	replaced := tuneStop == nil // someone else is waiting to restart the radio
	tuneStop = nil
	tuneNow.Phase = "saving"
	tuneMu.Unlock()
	if replaced {
		_ = writeAllRadioConfigs(loadConfig()) // before the other restart reads the file
	}
	close(done)

	from := t.cfg.RXOffset
	before, measured := t.ber[from]
	if !measured {
		before = tuneBad
	}
	after, ok := t.ber[best]
	if !ok {
		after = tuneBad
	}
	// With a cancel or a silence in the middle, nothing is changed.
	finished := !replaced && (t.end == "" || t.end == "limit")
	improved := finished && best != from && (after <= before-tuneTie || after <= before+tuneTie && t.end == "")
	phase, reason := "done", "kept"
	if !finished {
		phase, reason = "failed", nonEmpty(t.end, "cancelled")
	}
	c := loadConfig()
	if improved {
		old := [2]int{c.RXOffset, c.TXOffset}
		// The same crystal makes both frequencies, so the transmission moves together.
		c.RXOffset, c.TXOffset = best, c.TXOffset+best-from
		reason = "improved"
		if saveConfig(c) != nil {
			c.RXOffset, c.TXOffset = old[0], old[1]
			improved, phase, reason = false, "failed", "save"
		} else {
			tuneMu.Lock()
			tuneUndo = &old
			tuneMu.Unlock()
		}
	}
	if finished && phase == "done" {
		if !improved {
			after = before
		}
		resetBERWatch(c.RXOffset, after)
		note("OK", "ajuste automático: %d para %d Hz, BER %.1f%% para %.1f%%, %d testes", from, c.RXOffset, before, after, t.tests)
	} else {
		note("AVISO", "ajuste automático sem resultado (%s), %d testes", reason, t.tests)
	}
	if !replaced {
		_ = writeAllRadioConfigs(c) // the file still has the offset of the last test
		tuneRestart()
	}
	tuneSet(func(s *tuneState) {
		s.Active, s.Phase, s.Reason = false, phase, reason
		s.Before, s.After, s.To = round1(before), round1(after), c.RXOffset
	})
}

// undoTune goes back to the offsets from before the last tuning.
func undoTune() string {
	tuneMu.Lock()
	old := tuneUndo
	busy := tuneNow.Active
	if old != nil && !busy {
		tuneUndo = nil
		tuneNow = tuneState{}
	}
	tuneMu.Unlock()
	if old == nil || busy {
		return "Não há ajuste para desfazer."
	}
	c := loadConfig()
	c.RXOffset, c.TXOffset = old[0], old[1]
	if saveConfig(c) != nil {
		return "não foi possível salvar o ajuste"
	}
	resetBERWatch(c.RXOffset, -1)
	go tuneRestart()
	return ""
}
