package main

import (
	"bufio"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Who may talk through the radio side of this hotspot:
//   public  - anyone
//   private - only the owner (SelfOnly=1)
//   semi    - the owner plus the callsigns in AllowedCalls
// MMDVM-Host only has an allow list for D-Star (callsigns) and DMR (IDs). In the other
// modes "semi" behaves as private, and the panel says so.

const maxAllowedCalls = 60

var allowedCallRx = regexp.MustCompile(`^([A-Z0-9]{3,8}|[0-9]{7})$`)

const maxNXDNID = 65519

// nxdnIDLine tells MMDVM-Host who the owner is in NXDN. Without it the program uses 0, and with
// SelfOnly=1 nobody is accepted, not even the owner.
func nxdnIDLine(c Config) string {
	if c.NXDNID < 1 || c.NXDNID > maxNXDNID {
		return ""
	}
	return "Id=" + strconv.Itoa(c.NXDNID) + "\n"
}

func accessMode(c Config) string {
	switch {
	case c.Public:
		return "public"
	case c.SemiPublic:
		return "semi"
	}
	return "private"
}

// parseAllowedCalls accepts callsigns or DMR IDs separated by anything reasonable.
func parseAllowedCalls(raw string) (calls, invalid []string) {
	seen := map[string]bool{}
	for _, f := range strings.FieldsFunc(strings.ToUpper(raw), func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\r' || r == '\t'
	}) {
		if seen[f] {
			continue
		}
		seen[f] = true
		if !allowedCallRx.MatchString(f) || len(calls) >= maxAllowedCalls {
			invalid = append(invalid, f)
			continue
		}
		calls = append(calls, f)
	}
	return calls, invalid
}

// dmrIDsForCalls finds every DMR ID of each callsign in the local RadioID list.
func dmrIDsForCalls(calls []string) (ids, unresolved []string) {
	want := map[string]bool{}
	for _, c := range calls {
		if opIDRx.MatchString(c) {
			ids = append(ids, c)
		} else {
			want[c] = false
		}
	}
	if len(want) == 0 {
		return ids, nil
	}
	if f, err := os.Open(radioIDPath()); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			id, call := splitIDLine(sc.Text())
			if _, ok := want[call]; ok && id != "" {
				want[call] = true
				ids = append(ids, id)
			}
		}
	}
	for _, c := range calls {
		if found, ok := want[c]; ok && !found {
			unresolved = append(unresolved, c)
		}
	}
	return ids, unresolved
}

// whiteListLines splits the list because MMDVM-Host reads at most 499 bytes per line and
// adds up repeated WhiteList lines.
func whiteListLines(items []string) string {
	var b strings.Builder
	for len(items) > 0 {
		n := minInt(len(items), 40)
		b.WriteString("WhiteList=" + strings.Join(items[:n], ",") + "\n")
		items = items[n:]
	}
	return b.String()
}

func dstarWhiteList(c Config) string {
	if accessMode(c) != "semi" {
		return ""
	}
	var calls []string
	for _, x := range c.AllowedCalls {
		if !opIDRx.MatchString(x) {
			calls = append(calls, x)
		}
	}
	return whiteListLines(calls)
}

// dmrAccess returns SelfOnly and the allow list. The list only works with SelfOnly=0, and
// always contains the owner, so an empty or unknown list never opens the hotspot.
func dmrAccess(c Config) (selfOnly int, list string) {
	if accessMode(c) != "semi" {
		return boolInt(!c.Public), ""
	}
	own, _ := strconv.Atoi(c.DMRID)
	if own > 99999999 {
		own /= 100
	} else if own > 9999999 {
		own /= 10
	}
	if own == 0 {
		return 1, ""
	}
	ids, _ := dmrIDsForCalls(c.AllowedCalls)
	return 0, whiteListLines(append([]string{strconv.Itoa(own)}, ids...))
}
