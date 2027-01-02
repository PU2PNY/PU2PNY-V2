package main

import "testing"

func TestR45RefusedByTheReflector(t *testing.T) {
	log := "[INFO] DCS link to XLX026 C was refused\n"
	l, name := dstarLinkFromLog(log)
	if l.State != linkDisconnected || l.Reason != "refused" || name != "XLX026" || l.Module != "C" {
		t.Fatalf("%+v %s", l, name)
	}
	// what comes after is told apart, and a new link clears the refusal
	if l, _ = dstarLinkFromLog(log + "[INFO] DCS link to XLX026 C established\n"); l.State != linkConnected || l.Reason != "" {
		t.Fatalf("%+v", l)
	}
	if l, _ = dstarLinkFromLog(log + "[INFO] DCS link to XLX026 C has failed\n"); l.State != linkDisconnected || l.Reason != "" {
		t.Fatalf("%+v", l)
	}
	for _, kind := range []string{"DExtra", "D-Plus"} {
		if l, _ = dstarLinkFromLog("[INFO] " + kind + " link to XRF026 C was refused\n"); l.Reason != "refused" {
			t.Fatalf("%s: %+v", kind, l)
		}
	}
}
