package main

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RadioID list. The public dmrid.dat uses "ID;CALL;" lines sorted by ID.
//   - RadioID.dat: the list as downloaded. Looked up by binary search on disk, so a
//     Pi Zero never holds ~300k entries in RAM.
//   - DMRIds.dat:  "ID,CALL,FIRST,LAST" for MMDVM-Host and NextionDriver. Both load the
//     whole file in RAM and neither accepts ';', so boards with little memory get only
//     the operator's own country, Brazil, Portugal and the stations already heard.

const (
	radioIDMaxAge   = 20 * time.Hour
	fullIDListMinMB = 1000
)

func radioIDPath() string    { return filepath.Join(hostsDataDir(), "RadioID.dat") }
func displayIDsPath() string { return filepath.Join(hostsDataDir(), "DMRIds.dat") }

func splitIDLine(line string) (id, call string) {
	f := strings.FieldsFunc(line, func(r rune) bool {
		return r == ';' || r == ',' || r == '\t' || r == ' ' || r == '\r' || r == '\n'
	})
	if len(f) < 2 || !opIDRx.MatchString(f[0]) {
		return "", ""
	}
	return f[0], strings.ToUpper(f[1])
}

// normalizeRadioIDList keeps only valid lines and guarantees ascending ID order.
func normalizeRadioIDList(raw []byte) ([]byte, int) {
	type row struct {
		id   int
		line string
	}
	rows := make([]row, 0, len(raw)/16)
	sorted, last := true, 0
	for _, l := range strings.Split(string(raw), "\n") {
		id, call := splitIDLine(l)
		if id == "" {
			continue
		}
		n, _ := strconv.Atoi(id)
		if n < last {
			sorted = false
		}
		last = n
		rows = append(rows, row{n, id + ";" + call + ";\n"})
	}
	if !sorted {
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].id < rows[j].id })
	}
	var b bytes.Buffer
	b.Grow(len(raw))
	for _, r := range rows {
		b.WriteString(r.line)
	}
	return b.Bytes(), len(rows)
}

// lookupLocalDMRCall resolves a DMR ID to a callsign without network access.
func lookupLocalDMRCall(dmrID string) string {
	dmrID = strings.TrimSpace(dmrID)
	if !opIDRx.MatchString(dmrID) {
		return ""
	}
	want, _ := strconv.Atoi(dmrID)
	f, err := os.Open(radioIDPath())
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return ""
	}
	buf := make([]byte, 128)
	// lineAt returns the first complete line that starts at or after off.
	lineAt := func(off int64) (int, string) {
		n, _ := f.ReadAt(buf, off)
		b := buf[:n]
		if off > 0 {
			i := bytes.IndexByte(b, '\n')
			if i < 0 {
				return 0, ""
			}
			b = b[i+1:]
		}
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			b = b[:i]
		}
		id, call := splitIDLine(string(b))
		v, _ := strconv.Atoi(id)
		return v, call
	}
	lo, hi := int64(0), st.Size()
	for lo < hi {
		mid := (lo + hi) / 2
		id, call := lineAt(mid)
		switch {
		case id == want:
			return call
		case id == 0 || id > want:
			hi = mid
		default:
			lo = mid + 1
		}
	}
	if id, call := lineAt(lo); id == want {
		return call
	}
	return ""
}

func radioIDNeedsUpdate() bool {
	st, err := os.Stat(radioIDPath())
	return err != nil || st.Size() == 0 || time.Since(st.ModTime()) > radioIDMaxAge
}

// migrateLegacyIDList reuses the ';' list that older versions saved as DMRIds.dat.
func migrateLegacyIDList() {
	if _, err := os.Stat(radioIDPath()); err == nil {
		return
	}
	f, err := os.Open(displayIDsPath())
	if err != nil {
		return
	}
	head := make([]byte, 256)
	n, _ := io.ReadFull(f, head)
	_ = f.Close()
	if !bytes.Contains(head[:n], []byte(";")) {
		return
	}
	raw, err := os.ReadFile(displayIDsPath())
	if err != nil {
		return
	}
	if out, rows := normalizeRadioIDList(raw); rows > 0 {
		_ = writeFileAtomicSync(radioIDPath(), out, 0o644)
	}
}

// buildDisplayIDs writes DMRIds.dat. usable reports whether MMDVM-Host could already
// read the previous file (if not, it needs one reload to pick the names up).
var displayIDsMu sync.Mutex

func buildDisplayIDs(c Config) (changed, usable bool) {
	displayIDsMu.Lock()
	defer displayIDsMu.Unlock()
	src, err := os.Open(radioIDPath())
	if err != nil {
		return false, false
	}
	defer src.Close()
	_, totalMB := memoryMB()
	full := totalMB >= fullIDListMinMB
	prefixes := []string{"724", "268"}
	if len(c.DMRID) >= 3 {
		prefixes = append(prefixes, c.DMRID[:3])
	}
	known := knownOperatorNames()
	clean := strings.NewReplacer(",", " ", "\t", " ", "\n", " ", "\"", "")

	var out bytes.Buffer
	sc := bufio.NewScanner(src)
	for sc.Scan() {
		id, call := splitIDLine(sc.Text())
		if id == "" {
			continue
		}
		name, heard := known[id]
		keep := full || heard
		for _, p := range prefixes {
			keep = keep || strings.HasPrefix(id, p)
		}
		if !keep {
			continue
		}
		first, last, _ := strings.Cut(clean.Replace(name), " ")
		out.WriteString(id + "," + call + "," + first + "," + strings.TrimSpace(last) + "\n")
	}
	old, _ := os.ReadFile(displayIDsPath())
	usable = len(old) > 0 && !bytes.Contains(old[:minInt(len(old), 256)], []byte(";"))
	if out.Len() == 0 || bytes.Equal(old, out.Bytes()) {
		return false, usable
	}
	return writeFileAtomicSync(displayIDsPath(), out.Bytes(), 0o644) == nil, usable
}

// reloadRadioWhenIdle sends SIGHUP to MMDVM-Host. SIGHUP restarts the whole host, so
// it must never happen while someone is talking.
func reloadRadioWhenIdle() {
	for i := 0; i < 360; i++ {
		liveMu.Lock()
		busy := liveActive != nil || time.Since(liveLastSignal) < 20*time.Second
		liveMu.Unlock()
		// While it is still starting, SIGHUP ends it instead of reloading it.
		if !busy && radioBusy.Load() == 0 && modemMu.TryLock() {
			_, _ = run(2*time.Second, "killall", "-HUP", "MMDVM-Host")
			modemMu.Unlock()
			return
		}
		time.Sleep(10 * time.Second)
	}
}
