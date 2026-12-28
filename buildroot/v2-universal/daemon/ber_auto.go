package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Automatic RF BER detection & frequency offset calibration engine for PU2PNY-V2 Universal.
// Monitors real RF BER samples emitted by MMDVM-Host via MQTT. When rolling RF BER exceeds
// threshold (>1.2% over >=3 RF transmissions), steps RXOffset/TXOffset cleanly in safe
// increments (±100 Hz coarse -> ±50 Hz fine, bounded to ±1200 Hz) between transmissions,
// remembers every tested offset's average BER, and locks onto the lowest-BER offset.

type BERSample struct {
	Timestamp string  `json:"timestamp"`
	Callsign  string  `json:"callsign"`
	BER       float64 `json:"ber"`
	OffsetHz  int     `json:"offset_hz"`
}

type BEROffsetStat struct {
	OffsetHz int     `json:"offset_hz"`
	AvgBER   float64 `json:"avg_ber"`
	Samples  int     `json:"samples"`
	LastSeen string  `json:"last_seen"`
}

type AutoBERState struct {
	Enabled      bool                   `json:"enabled"`
	Status       string                 `json:"status"` // monitoring, tuning, optimal, disabled
	Message      string                 `json:"message"`
	Threshold    float64                `json:"threshold"`
	BestOffsetHz int                    `json:"best_offset_hz"`
	BestBER      float64                `json:"best_ber"`
	LastAdjustAt string                 `json:"last_adjust_at,omitempty"`
	StepIndex    int                    `json:"step_index"`
	Samples      []BERSample            `json:"samples"`
	Tested       map[int]*BEROffsetStat `json:"tested"`
}

var (
	autoBERMu    sync.Mutex
	autoBERCache *AutoBERState
	// Safe symmetric search schedule around 0 Hz (coarse ±100 Hz steps up to ±1000 Hz)
	berSearchOffsets = []int{0, -100, 100, -200, 200, -300, 300, -400, 400, -500, 500, -600, 600, -800, 800, -1000, 1000}
)

func autoBERStatePath() string { return filepath.Join(dataDir, "ber-auto.json") }

func loadAutoBERLocked() *AutoBERState {
	if autoBERCache != nil {
		return autoBERCache
	}
	st := &AutoBERState{
		Enabled:   true,
		Status:    "monitoring",
		Message:   "Monitorando BER de RF automaticamente (limite 1.2%).",
		Threshold: 1.2,
		BestBER:   99.9,
		Tested:    map[int]*BEROffsetStat{},
	}
	if b, err := os.ReadFile(autoBERStatePath()); err == nil {
		_ = json.Unmarshal(b, st)
	}
	if st.Threshold <= 0 {
		st.Threshold = 1.2
	}
	if st.Tested == nil {
		st.Tested = map[int]*BEROffsetStat{}
	}
	autoBERCache = st
	return st
}

func saveAutoBERLocked(st *AutoBERState) {
	_ = os.MkdirAll(filepath.Dir(autoBERStatePath()), 0o755)
	if b, err := json.MarshalIndent(st, "", "  "); err == nil {
		_ = os.WriteFile(autoBERStatePath(), b, 0o644)
	}
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func pickNextOffsetLocked(st *AutoBERState, current int) (next int, found bool) {
	// 1. If we already have a good offset (< 1.0%) and current is worse, revert to best!
	if st.BestBER < 1.0 && st.BestOffsetHz != current {
		return st.BestOffsetHz, true
	}
	// 2. Try ±50 Hz fine tuning around the current best offset if best is still > 0.7%
	if st.BestBER < 99.0 && st.BestBER > 0.7 {
		for _, delta := range []int{-50, 50} {
			cand := st.BestOffsetHz + delta
			if cand >= -1200 && cand <= 1200 && st.Tested[cand] == nil {
				return cand, true
			}
		}
	}
	// 3. Otherwise explore next untried coarse offset near current/best
	for _, off := range berSearchOffsets {
		if st.Tested[off] == nil {
			return off, true
		}
	}
	// 4. All search offsets tested: lock onto the lowest average BER offset!
	if st.BestBER < 99.0 && st.BestOffsetHz != current {
		return st.BestOffsetHz, true
	}
	return current, false
}

// recordRFBERSample ingests an RF transmission's BER and automatically tunes RXOffset/TXOffset
// when high BER persists across >=3 transmissions on the current offset.
func recordRFBERSample(call string, ber float64) {
	if ber <= 0 || ber > 50 {
		return
	}
	cfg := loadConfig()
	curOff := cfg.RXOffset
	now := time.Now().UTC()

	autoBERMu.Lock()
	st := loadAutoBERLocked()
	s := BERSample{
		Timestamp: now.Format(time.RFC3339),
		Callsign:  call,
		BER:       round1(ber),
		OffsetHz:  curOff,
	}
	st.Samples = append([]BERSample{s}, st.Samples...)
	if len(st.Samples) > 40 {
		st.Samples = st.Samples[:40]
	}

	stat := st.Tested[curOff]
	if stat == nil {
		stat = &BEROffsetStat{OffsetHz: curOff}
		st.Tested[curOff] = stat
	}
	stat.AvgBER = round1(((stat.AvgBER * float64(stat.Samples)) + ber) / float64(stat.Samples+1))
	stat.Samples++
	stat.LastSeen = s.Timestamp

	// Update global best offset whenever an offset has >=2 samples (or 1 sample < 0.8%)
	if (stat.Samples >= 2 || stat.AvgBER < 0.8) && stat.AvgBER < st.BestBER {
		st.BestBER = stat.AvgBER
		st.BestOffsetHz = curOff
	}

	if !st.Enabled {
		st.Status = "disabled"
		st.Message = "Auto-BER desativado pelo operador."
		saveAutoBERLocked(st)
		autoBERMu.Unlock()
		return
	}

	// Count recent consecutive samples at the current offset
	sameCnt := 0
	sameSum := 0.0
	for _, x := range st.Samples {
		if x.OffsetHz != curOff {
			break
		}
		sameCnt++
		sameSum += x.BER
		if sameCnt >= 3 {
			break
		}
	}
	avgCur := 0.0
	if sameCnt > 0 {
		avgCur = round1(sameSum / float64(sameCnt))
	}

	if sameCnt >= 2 && avgCur <= st.Threshold {
		st.Status = "optimal"
		st.Message = fmt.Sprintf("BER excelente (%.1f%%) com offset %d Hz.", avgCur, curOff)
		saveAutoBERLocked(st)
		autoBERMu.Unlock()
		return
	}

	// Trigger automatic offset adjustment after >=3 RF samples with average BER > threshold
	// and at least 45s since last adjustment (never interrupt mid-QSO!)
	lastAdj, _ := time.Parse(time.RFC3339, st.LastAdjustAt)
	// (nor a Direct call, which has silences between one PTT and the next).
	if !directHeld.Load() && sameCnt >= 3 && avgCur > st.Threshold && time.Since(lastAdj) >= 45*time.Second {
		nextOff, ok := pickNextOffsetLocked(st, curOff)
		if ok && nextOff != curOff {
			st.Status = "tuning"
			st.LastAdjustAt = now.Format(time.RFC3339)
			st.StepIndex++
			st.Message = fmt.Sprintf("BER alto (%.1f%% em %d Hz). Auto-BER ajustou RX/TX Offset para %d Hz — transmita novamente para validar.", avgCur, curOff, nextOff)
			saveAutoBERLocked(st)
			autoBERMu.Unlock()

			// Apply offset cleanly and restart MMDVM-Host
			c := loadConfig()
			c.RXOffset = nextOff
			c.TXOffset = nextOff
			if saveConfig(c) == nil {
				go restartRadio()
			}
			return
		}
	}

	if avgCur > st.Threshold {
		st.Status = "tuning"
		st.Message = fmt.Sprintf("BER elevado (%.1f%% em %d Hz, %d/3 amostras). Aguardando próximas transmissões RF para auto-ajuste.", avgCur, curOff, sameCnt)
	} else {
		st.Status = "monitoring"
		st.Message = fmt.Sprintf("Monitorando BER RF (média %.1f%% em %d Hz).", avgCur, curOff)
	}
	saveAutoBERLocked(st)
	autoBERMu.Unlock()
}

func autoBERSnapshot() map[string]any {
	c := loadConfig()
	autoBERMu.Lock()
	st := loadAutoBERLocked()
	testedList := make([]BEROffsetStat, 0, len(st.Tested))
	for _, v := range st.Tested {
		testedList = append(testedList, *v)
	}
	avgRecent := 0.0
	cnt := 0
	for _, x := range st.Samples {
		if x.OffsetHz == c.RXOffset {
			avgRecent += x.BER
			cnt++
			if cnt >= 5 {
				break
			}
		}
	}
	if cnt > 0 {
		avgRecent = round1(avgRecent / float64(cnt))
	}
	bestBER := st.BestBER
	if bestBER >= 99.0 {
		bestBER = 0
	}
	out := map[string]any{
		"ok":             true,
		"enabled":        st.Enabled,
		"status":         st.Status,
		"message":        st.Message,
		"threshold":      st.Threshold,
		"current_offset": c.RXOffset,
		"tx_offset":      c.TXOffset,
		"avg_ber":        avgRecent,
		"best_offset":    st.BestOffsetHz,
		"best_ber":       bestBER,
		"last_adjust_at": st.LastAdjustAt,
		"samples":        st.Samples,
		"tested":         testedList,
	}
	autoBERMu.Unlock()
	return out
}

func berAutoHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, 200, autoBERSnapshot())
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "GET or POST", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	var in struct {
		Action  string `json:"action"`
		Enabled *bool  `json:"enabled"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "pedido inválido"})
		return
	}

	switch in.Action {
	case "toggle", "":
		if in.Enabled != nil {
			autoBERMu.Lock()
			st := loadAutoBERLocked()
			st.Enabled = *in.Enabled
			if st.Enabled {
				st.Status = "monitoring"
				st.Message = "Auto-BER ativado: monitorando transmissões RF."
			} else {
				st.Status = "disabled"
				st.Message = "Auto-BER desativado pelo operador."
			}
			saveAutoBERLocked(st)
			autoBERMu.Unlock()
		}
	case "step_now":
		c := loadConfig()
		autoBERMu.Lock()
		st := loadAutoBERLocked()
		nextOff, ok := pickNextOffsetLocked(st, c.RXOffset)
		if !ok {
			nextOff = c.RXOffset - 100
			if nextOff < -1000 {
				nextOff = 100
			}
		}
		st.Status = "tuning"
		st.LastAdjustAt = time.Now().UTC().Format(time.RFC3339)
		st.Message = fmt.Sprintf("Testando próximo ajuste automático de offset: %d Hz. Faça 2–3 transmissões RF curtas para medir o BER.", nextOff)
		saveAutoBERLocked(st)
		autoBERMu.Unlock()
		c.RXOffset = nextOff
		c.TXOffset = nextOff
		_ = saveConfig(c)
		go restartRadio()
	case "apply_best":
		autoBERMu.Lock()
		st := loadAutoBERLocked()
		best := st.BestOffsetHz
		bestBER := st.BestBER
		st.Status = "optimal"
		st.Message = fmt.Sprintf("Melhor offset aplicado: %d Hz (BER %.1f%%).", best, bestBER)
		saveAutoBERLocked(st)
		autoBERMu.Unlock()
		c := loadConfig()
		c.RXOffset = best
		c.TXOffset = best
		_ = saveConfig(c)
		go restartRadio()
	case "reset":
		autoBERMu.Lock()
		autoBERCache = &AutoBERState{
			Enabled:   true,
			Status:    "monitoring",
			Message:   "Histórico Auto-BER reiniciado. Monitorando transmissões RF.",
			Threshold: 1.2,
			BestBER:   99.9,
			Tested:    map[int]*BEROffsetStat{},
		}
		saveAutoBERLocked(autoBERCache)
		autoBERMu.Unlock()
	}
	writeJSON(w, 200, autoBERSnapshot())
}
