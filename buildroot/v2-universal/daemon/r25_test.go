package main

import (
	"encoding/binary"
	"net"
	"testing"
)

func TestR25AutoBERNeverRestartsOrMutatesConfig(t *testing.T) {
	setupTestEnv(t)
	autoBERMu.Lock()
	autoBERCache = nil
	autoBERMu.Unlock()
	t.Cleanup(func() {
		autoBERMu.Lock()
		autoBERCache = nil
		autoBERMu.Unlock()
	})
	c := defaultConfig()
	c.Callsign = "PU2PNY"
	c.Protocol = "DMR"
	c.RXOffset = 0
	c.TXOffset = 0
	if err := saveConfig(c); err != nil {
		t.Fatal(err)
	}
	recordRFBERSample("PU2PNY", 4.5)
	recordRFBERSample("PU2PNY", 3.8)
	recordRFBERSample("PU2PNY", 4.2)

	after := loadConfig()
	if after.RXOffset != 0 || after.TXOffset != 0 {
		t.Fatalf("Auto-BER changed offsets automatically: rx=%d tx=%d", after.RXOffset, after.TXOffset)
	}
	snap := autoBERSnapshot()
	if snap["status"] != "tuning" {
		t.Fatalf("expected tuning status, got %v", snap["status"])
	}
	if snap["suggested_offset"] == 0 {
		t.Fatalf("expected non-zero suggested_offset, got %v", snap["suggested_offset"])
	}
}

func TestR25PureGoIPv4OfAndMDNSAdditionalA(t *testing.T) {
	mdnsTestTimes(t)
	// Loopback is excluded by ipv4Of; missing iface returns nil without spawning shells.
	if got := ipv4Of("lo"); len(got) != 0 {
		t.Fatalf("expected ipv4Of(lo) to exclude loopback, got %v", got)
	}
	if got := ipv4Of("nonexistent-iface-r25"); len(got) != 0 {
		t.Fatalf("expected nil for missing iface, got %v", got)
	}

	pkt := mdnsNoRecordWithA(42, "pu2pny-v2.local", net.IPv4(192, 168, 68, 108))
	if an := binary.BigEndian.Uint16(pkt[6:8]); an != 1 {
		t.Fatalf("expected ANCOUNT=1 (NSEC), got %d", an)
	}
	if ar := binary.BigEndian.Uint16(pkt[10:12]); ar != 1 {
		t.Fatalf("expected ARCOUNT=1 (Additional A), got %d", ar)
	}
	if ans := mdnsAnswers(pkt); len(ans) != 0 {
		t.Fatalf("mdnsAnswers must ignore NSEC/additional section, got %v", ans)
	}
	diag := mdnsDiagMap()
	for _, k := range []string{"running", "ipv6", "iface", "ip", "host", "recv", "queries", "sent", "last_err"} {
		if _, ok := diag[k]; !ok {
			t.Fatalf("mdnsDiagMap missing key %q: %v", k, diag)
		}
	}
}
