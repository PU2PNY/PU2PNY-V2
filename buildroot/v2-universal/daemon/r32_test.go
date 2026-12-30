package main

import "testing"

func TestMissedReleases(t *testing.T) {
	h := []otaRelease{{Revision: "R33"}, {Revision: "R32"}, {Revision: "R30"}, {Revision: "R28"}}
	for in, want := range map[string]int{"R33": 0, "R32": 1, "R31": 2, "R28": 3, "R9": 4, "": 4, "x": 4} {
		if got := missedReleases(h, in); len(got) != want || (want > 0 && got[0].Revision != "R33") {
			t.Fatal(in, got)
		}
	}
	if got := missedReleases(nil, "R1"); got == nil || len(got) != 0 {
		t.Fatal("lista nula quebraria o painel")
	}
}
