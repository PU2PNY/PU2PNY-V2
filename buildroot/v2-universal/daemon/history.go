package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// History of every transmission, kept on the card until space runs short.
//
//   - Each transmission is one line of history/NNNNNN.jsonl. Lines are written together,
//     every two minutes at most, to spare the card.
//   - Memory holds only an index (one entry per station) and the last 24 hours. The lines
//     of a station are read from the card when someone opens it.
//   - When the card gets short of space, the oldest file goes away. The space needed by an
//     update is never used.

const (
	histSegMax    = 512 << 10 // size of each file
	histReserveMB = 60        // always left free for updates and settings
	histKeepMin   = 1 << 20   // kept even on a full card
	histDayMax    = 5000      // transmissions of the last 24 hours in memory
	histDay       = 24 * time.Hour
	histFlush     = 2 * time.Minute
	histClockOK   = 2025 // before the internet gives the time, the clock is in 1970
)

type histRec struct {
	Key      string  `json:"k"` // first field: the reader looks for it at the start of the line
	TS       string  `json:"t"`
	Mode     string  `json:"m,omitempty"`
	Dir      string  `json:"d,omitempty"`
	Call     string  `json:"c,omitempty"`
	CallMod  string  `json:"cm,omitempty"`
	Suffix   string  `json:"sx,omitempty"`
	Gateway  string  `json:"g,omitempty"`
	Module   string  `json:"mo,omitempty"`
	ID       string  `json:"i,omitempty"`
	Name     string  `json:"n,omitempty"`
	City     string  `json:"ci,omitempty"`
	State    string  `json:"st,omitempty"`
	Country  string  `json:"co,omitempty"`
	CC       string  `json:"cc,omitempty"`
	Target   string  `json:"tg,omitempty"`
	Slot     int     `json:"sl,omitempty"`
	Alias    string  `json:"ta,omitempty"`
	BER      float64 `json:"b,omitempty"`
	RSSI     int     `json:"r,omitempty"`
	Loss     float64 `json:"l,omitempty"`
	Duration float64 `json:"s,omitempty"`
	DayOnly  bool    `json:"x,omitempty"` // erased from the history, still in the 24 hours of Ao Vivo

	at time.Time // when it ended, to fix the time once the clock is right
}

type histMode struct {
	n    int
	last *histRec
}

type histStation struct {
	modes  map[string]*histMode
	places map[string]bool // gateways and targets, for the search
	segs   map[int]bool
}

type histSeg struct {
	id   int
	size int64
}

type histStore struct {
	mu       sync.Mutex
	stations map[string]*histStation
	day      []*histRec // oldest first
	pending  []*histRec // not on the card yet, oldest first
	segs     []histSeg  // oldest first
	loading  bool

	flushMu sync.Mutex // one writer at a time
}

var (
	hist       = newHistStore()
	histFreeMB = freeMB
)

func newHistStore() *histStore { return &histStore{stations: map[string]*histStation{}} }

func histDir() string             { return setupStatePath("history") }
func histSegPath(id int) string   { return filepath.Join(histDir(), fmt.Sprintf("%06d.jsonl", id)) }
func histModeKey(m string) string { return strings.ReplaceAll(strings.ToUpper(m), "-", "") }

func histTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func histFrom(ev LiveEvent) *histRec {
	key := sanitizeCallBase(ev.Callsign)
	if key == "" {
		key = sanitizeCallBase(ev.DMRID)
	}
	return &histRec{Key: key, TS: ev.Timestamp, Mode: ev.Mode, Dir: ev.Direction, Call: ev.Callsign,
		CallMod: ev.CallModule, Suffix: ev.Suffix, Gateway: ev.Gateway, Module: ev.Module, ID: ev.DMRID,
		Name: ev.Name, City: ev.City, State: ev.StateRegion, Country: ev.Country, CC: ev.CountryCode,
		Target: ev.Target, Slot: ev.Slot, Alias: ev.TalkerAlias, BER: ev.BER, RSSI: ev.RSSI,
		Loss: ev.Loss, Duration: ev.Duration, at: time.Now()}
}

func (r *histRec) event() LiveEvent {
	return LiveEvent{Timestamp: r.TS, Mode: r.Mode, Direction: r.Dir, Callsign: r.Call,
		CallModule: r.CallMod, Suffix: r.Suffix, Gateway: r.Gateway, Module: r.Module, DMRID: r.ID,
		Name: r.Name, City: r.City, StateRegion: r.State, Country: r.Country, CountryCode: r.CC,
		Target: r.Target, Slot: r.Slot, TalkerAlias: r.Alias, BER: r.BER, RSSI: r.RSSI,
		Loss: r.Loss, Duration: r.Duration, State: "ended"}
}

// indexLocked counts one transmission. seg 0 means it is not on the card yet.
func (h *histStore) indexLocked(r *histRec, seg int) {
	st := h.stations[r.Key]
	if st == nil {
		st = &histStation{modes: map[string]*histMode{}, places: map[string]bool{}, segs: map[int]bool{}}
		h.stations[r.Key] = st
	}
	mk := histModeKey(r.Mode)
	m := st.modes[mk]
	if m == nil {
		m = &histMode{last: r}
		st.modes[mk] = m
	}
	m.n++
	if r.TS >= m.last.TS {
		m.last = r
	}
	for _, p := range []string{r.Gateway, r.Module, r.Target} {
		if p != "" && len(st.places) < 40 {
			st.places[p] = true
		}
	}
	if seg > 0 {
		st.segs[seg] = true
	}
}

// add is called with liveMu held, so it never touches the card.
func (h *histStore) add(ev LiveEvent) {
	r := histFrom(ev)
	if r.Key == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.indexLocked(r, 0)
	h.pending = append(h.pending, r)
	h.day = append(h.day, r)
	h.trimDayLocked()
}

func (h *histStore) trimDayLocked() {
	n := len(h.day) - histDayMax
	if n < 0 {
		n = 0
	}
	if now := time.Now(); now.Year() >= histClockOK {
		cut := histTime(now.Add(-histDay))
		for n < len(h.day) && h.day[n].TS < cut && h.day[n].TS >= "2025" {
			n++
		}
	}
	if n > 0 {
		h.day = append([]*histRec(nil), h.day[n:]...)
	}
}

func readHistSeg(id int, limit int64, fn func(line []byte)) error {
	f, err := os.Open(histSegPath(id))
	if err != nil {
		return err
	}
	defer f.Close()
	var src io.Reader = f
	if limit >= 0 {
		src = io.LimitReader(f, limit)
	}
	sc := bufio.NewScanner(src)
	sc.Buffer(make([]byte, 64<<10), 256<<10)
	for sc.Scan() {
		fn(sc.Bytes())
	}
	return sc.Err()
}

func parseHistLine(line []byte) *histRec {
	r := &histRec{}
	if json.Unmarshal(line, r) != nil || r.Key == "" || r.TS == "" {
		return nil // half a line, from a power cut
	}
	return r
}

// load reads what is on the card, newest file first, without holding up the radio.
func (h *histStore) load() {
	h.flushMu.Lock()
	defer h.flushMu.Unlock()
	var ids []int
	files, _ := os.ReadDir(histDir())
	for _, f := range files {
		if id, err := strconv.Atoi(strings.TrimSuffix(f.Name(), ".jsonl")); err == nil && id > 0 && strings.HasSuffix(f.Name(), ".jsonl") {
			ids = append(ids, id)
		}
	}
	sort.Ints(ids)
	h.mu.Lock()
	h.loading = true
	h.mu.Unlock()
	var cut string
	for i := len(ids) - 1; i >= 0; i-- {
		id := ids[i]
		var recs []*histRec
		_ = readHistSeg(id, -1, func(line []byte) {
			if r := parseHistLine(line); r != nil {
				recs = append(recs, r)
			}
		})
		var size int64
		if st, err := os.Stat(histSegPath(id)); err == nil {
			size = st.Size()
		}
		if cut == "" && len(recs) > 0 {
			if t, err := time.Parse(time.RFC3339, recs[len(recs)-1].TS); err == nil {
				cut = histTime(t.Add(-histDay))
			}
		}
		h.mu.Lock()
		h.segs = append([]histSeg{{id, size}}, h.segs...)
		var day []*histRec
		for _, r := range recs {
			if !r.DayOnly {
				h.indexLocked(r, id)
			}
			if cut != "" && r.TS >= cut {
				day = append(day, r)
			}
		}
		if len(day) > 0 && len(h.day) < histDayMax {
			h.day = append(day, h.day...)
			h.trimDayLocked()
		}
		h.mu.Unlock()
	}
	h.mu.Lock()
	h.loading = false
	h.mu.Unlock()
}

// fixClockLocked gives the right time to what was heard before the internet set the clock.
// It returns false while the clock is still wrong.
func (h *histStore) fixClockLocked() bool {
	now := time.Now()
	if now.Year() < histClockOK {
		return false
	}
	for _, r := range h.pending {
		if r.TS < "2025" && !r.at.IsZero() {
			r.TS = histTime(now.Add(-time.Since(r.at)))
		}
	}
	return true
}

func (h *histStore) flush() error {
	h.flushMu.Lock()
	defer h.flushMu.Unlock()
	return h.flushHeld()
}

func (h *histStore) flushHeld() error {
	h.mu.Lock()
	if len(h.pending) == 0 || !h.fixClockLocked() {
		h.mu.Unlock()
		return nil
	}
	recs := append([]*histRec(nil), h.pending...)
	var buf bytes.Buffer
	for _, r := range recs {
		b, _ := json.Marshal(r)
		buf.Write(b)
		buf.WriteByte('\n')
	}
	seg := histSeg{id: 1}
	if n := len(h.segs); n > 0 {
		seg = h.segs[n-1]
		if seg.size >= histSegMax {
			seg = histSeg{id: seg.id + 1}
		}
	}
	h.mu.Unlock()

	size, err := appendHistSeg(seg.id, buf.Bytes())
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.pending = append([]*histRec(nil), h.pending[len(recs):]...)
	if n := len(h.segs); n > 0 && h.segs[n-1].id == seg.id {
		h.segs[n-1].size = size
	} else {
		h.segs = append(h.segs, histSeg{seg.id, size})
	}
	for _, r := range recs {
		if st := h.stations[r.Key]; st != nil {
			st.segs[seg.id] = true
		}
	}
	h.mu.Unlock()
	h.makeRoom()
	return nil
}

func appendHistSeg(id int, data []byte) (int64, error) {
	if err := os.MkdirAll(histDir(), 0o755); err != nil {
		return 0, err
	}
	f, err := os.OpenFile(histSegPath(id), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	old := st.Size()
	if old > 0 { // a power cut may have left half a line
		var b [1]byte
		if _, err := f.ReadAt(b[:], old-1); err == nil && b[0] != '\n' {
			data = append([]byte{'\n'}, data...)
		}
	}
	if _, err := f.WriteAt(data, old); err != nil {
		_ = f.Truncate(old)
		return old, err
	}
	return old + int64(len(data)), f.Sync()
}

// makeRoom removes the oldest files while the card is short of space.
func (h *histStore) makeRoom() {
	for {
		free := histFreeMB(setupDataDir)
		h.mu.Lock()
		var total int64
		for _, s := range h.segs {
			total += s.size
		}
		if free < 0 || free >= histReserveMB || len(h.segs) < 2 || total <= histKeepMin {
			h.mu.Unlock()
			return
		}
		old := h.segs[0]
		h.mu.Unlock()

		gone := map[string]map[string]int{}
		_ = readHistSeg(old.id, -1, func(line []byte) {
			if r := parseHistLine(line); r != nil && !r.DayOnly {
				if gone[r.Key] == nil {
					gone[r.Key] = map[string]int{}
				}
				gone[r.Key][histModeKey(r.Mode)]++
			}
		})
		if os.Remove(histSegPath(old.id)) != nil {
			return
		}
		h.mu.Lock()
		h.segs = append([]histSeg(nil), h.segs[1:]...)
		for key, modes := range gone {
			st := h.stations[key]
			if st == nil {
				continue
			}
			delete(st.segs, old.id)
			for mk, n := range modes {
				if m := st.modes[mk]; m != nil {
					if m.n -= n; m.n <= 0 {
						delete(st.modes, mk)
					}
				}
			}
			if len(st.modes) == 0 {
				delete(h.stations, key)
			}
		}
		h.mu.Unlock()
	}
}

// clear erases the whole history. With keepDay, Ao Vivo goes on showing its 24 hours.
func (h *histStore) clear(keepDay bool) error {
	h.flushMu.Lock()
	defer h.flushMu.Unlock()
	h.mu.Lock()
	h.fixClockLocked()
	h.trimDayLocked()
	old := h.segs
	next := 1
	if n := len(old); n > 0 {
		next = old[n-1].id + 1
	}
	var buf bytes.Buffer
	if keepDay {
		for _, r := range h.day {
			if r.TS < "2025" {
				continue
			}
			c := *r
			c.DayOnly = true
			b, _ := json.Marshal(&c)
			buf.Write(b)
			buf.WriteByte('\n')
		}
	} else {
		h.day = nil
	}
	h.stations = map[string]*histStation{}
	h.pending, h.segs = nil, nil
	h.mu.Unlock()

	var fail error
	for _, s := range old {
		if err := os.Remove(histSegPath(s.id)); err != nil && !os.IsNotExist(err) {
			fail = err
		}
	}
	if buf.Len() > 0 {
		if size, err := appendHistSeg(next, buf.Bytes()); err == nil {
			h.mu.Lock()
			h.segs = []histSeg{{next, size}}
			h.mu.Unlock()
		}
	}
	if !keepDay {
		_ = os.RemoveAll(histDir())
	}
	return fail
}

func startHistory() {
	hist.load()
	go func() {
		c := make(chan os.Signal, 1)
		signal.Notify(c, syscall.SIGTERM)
		<-c
		_ = hist.flush()
		os.Exit(0)
	}()
	for {
		time.Sleep(histFlush)
		if err := hist.flush(); err != nil {
			fmt.Printf("history: not saved: %v\n", err)
		}
	}
}

// ---- what the panel asks ---------------------------------------------------

var histFold = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "ê", "e", "è", "e",
	"í", "i", "ó", "o", "ô", "o", "õ", "o", "ö", "o", "ú", "u", "ü", "u", "ç", "c", "ñ", "n")

func histPlain(s string) string { return histFold.Replace(strings.ToLower(s)) }

func (r *histRec) matches(q string, places map[string]bool) bool {
	if q == "" {
		return true
	}
	s := strings.Join([]string{r.Key, r.Call, r.ID, r.Name, r.Alias, r.City, r.State, r.Country, r.Mode, r.Gateway, r.Module, r.Target}, " ")
	if strings.Contains(histPlain(s), q) {
		return true
	}
	for p := range places {
		if strings.Contains(histPlain(p), q) {
			return true
		}
	}
	return false
}

type histRow struct {
	Key   string    `json:"key"`
	Count int       `json:"count"`
	Last  LiveEvent `json:"last"`
}

// dayIndexLocked groups the last 24 hours the same way as the whole history.
func (h *histStore) dayIndexLocked() map[string]*histStation {
	h.trimDayLocked()
	d := newHistStore()
	for _, r := range h.day {
		d.indexLocked(r, 0)
	}
	return d.stations
}

func (h *histStore) list(day bool, mode, q string, limit int) map[string]any {
	q = histPlain(strings.TrimSpace(q))
	h.mu.Lock()
	h.fixClockLocked()
	src := h.stations
	if day {
		src = h.dayIndexLocked()
	}
	counts := map[string]int{"ALL": 0}
	type found struct {
		key  string
		n    int
		last *histRec
	}
	var rows []found
	total := 0
	for key, st := range src {
		f := found{key: key}
		hit := false
		for mk, m := range st.modes {
			counts[mk] += m.n
			counts["ALL"] += m.n
			if mode != "" && mode != mk {
				continue
			}
			f.n += m.n
			if f.last == nil || m.last.TS > f.last.TS {
				f.last = m.last
			}
			hit = hit || m.last.matches(q, st.places)
		}
		if hit {
			rows = append(rows, f)
			total += f.n
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].last.TS != rows[j].last.TS {
			return rows[i].last.TS > rows[j].last.TS
		}
		return rows[i].key < rows[j].key
	})
	n := len(rows)
	if len(rows) > limit {
		rows = rows[:limit]
	}
	out := make([]histRow, len(rows))
	for i, f := range rows {
		out[i] = histRow{Key: f.key, Count: f.n, Last: f.last.event()}
	}
	var size int64
	for _, s := range h.segs {
		size += s.size
	}
	loading := h.loading
	h.mu.Unlock()
	for i := range out {
		enrichHist(&out[i].Last, i < 12)
	}
	return map[string]any{"rows": out, "stations": n, "total": total, "counts": counts, "bytes": size, "loading": loading}
}

// enrichHist adds photo and newer data, without losing what was saved with the transmission.
func enrichHist(ev *LiveEvent, fetch bool) {
	was := *ev
	enrichLiveEvent(ev, fetch)
	if ev.City == "" && ev.StateRegion == "" {
		ev.City, ev.StateRegion = was.City, was.StateRegion
	}
	if ev.CountryCode == "" {
		ev.Country, ev.CountryCode = was.Country, was.CountryCode
	}
}

// station returns the transmissions of one station, newest first.
func (h *histStore) station(day bool, key, mode string, limit int) ([]LiveEvent, bool) {
	want := func(r *histRec) bool { return r.Key == key && (mode == "" || histModeKey(r.Mode) == mode) }
	out := []LiveEvent{}
	h.mu.Lock()
	h.fixClockLocked()
	src := h.pending
	if day {
		h.trimDayLocked()
		src = h.day
	}
	for i := len(src) - 1; i >= 0 && len(out) <= limit; i-- {
		if want(src[i]) {
			out = append(out, src[i].event())
		}
	}
	var segs []histSeg
	if st := h.stations[key]; !day && st != nil {
		for i := len(h.segs) - 1; i >= 0; i-- {
			if st.segs[h.segs[i].id] {
				segs = append(segs, h.segs[i])
			}
		}
	}
	h.mu.Unlock()

	head := []byte(`{"k":"` + key + `",`)
	for _, s := range segs {
		if len(out) > limit {
			break
		}
		var found []LiveEvent
		_ = readHistSeg(s.id, s.size, func(line []byte) {
			if !bytes.HasPrefix(line, head) {
				return
			}
			if r := parseHistLine(line); r != nil && !r.DayOnly && want(r) {
				found = append(found, r.event())
			}
		})
		for i := len(found) - 1; i >= 0; i-- {
			out = append(out, found[i])
		}
	}
	if len(out) > limit {
		return out[:limit], true
	}
	return out, false
}

func histQuery(r *http.Request, def int) (day bool, mode string, limit int) {
	q := r.URL.Query()
	mode = histModeKey(q.Get("mode"))
	if mode == "ALL" {
		mode = ""
	}
	limit, _ = strconv.Atoi(q.Get("limit"))
	if limit < 1 {
		limit = def
	}
	return q.Get("scope") == "day", mode, min(limit, 1000)
}

func historyStationsHandler(w http.ResponseWriter, r *http.Request) {
	day, mode, limit := histQuery(r, 25)
	writeJSON(w, 200, hist.list(day, mode, r.URL.Query().Get("q"), limit))
}

func historyEventsHandler(w http.ResponseWriter, r *http.Request) {
	day, mode, limit := histQuery(r, 50)
	evs, more := hist.station(day, sanitizeCallBase(r.URL.Query().Get("key")), mode, limit)
	writeJSON(w, 200, map[string]any{"events": evs, "more": more})
}

func historyClearHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if err := hist.clear(true); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "Não consegui apagar todo o histórico. Tente de novo."})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
