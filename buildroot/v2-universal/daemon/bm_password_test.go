package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDMRPasswordSurvivesTheINI(t *testing.T) {
	for pw, want := range map[string]string{
		"passw0rd": "passw0rd", "a b$%=;1": "a b$%=;1", // as before
		"#abc": `"#abc"`, "ab#c": `"ab#c"`, " abc": `" abc"`, `"x"`: `""x""`,
	} {
		s := formatDMRNetworkSection(1, "BM", "7244669", "h", 62031, 62033, pw, "BrandMeister", nil, "")
		if !strings.Contains(s, "\nPassword="+want+"\n") {
			t.Errorf("%q: %s", pw, s)
		}
	}
}

func TestGatewayDeathSaysWhy(t *testing.T) {
	old := dmrGatewayLog
	defer func() { dmrGatewayLog = old }()
	dmrGatewayLog = filepath.Join(t.TempDir(), "log")
	for text, want := range map[string]string{
		"E: BM, Could not lookup the address of the master":        "lookup",
		"DMRNetwork.cpp:88: Assertion `!password.empty()' failed.": "auth",
		"anything": "gateway_off",
	} {
		_ = os.WriteFile(dmrGatewayLog, []byte(text), 0o600)
		if got := gatewayDeath("DMRGateway"); got != want {
			t.Errorf("%q: %s", text, got)
		}
	}
	if gatewayDeath("YSFGateway") != "gateway_off" {
		t.Error("only DMRGateway has its log read")
	}
}
