package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNanoPiBoardProfiles(t *testing.T) {
	cases := []struct {
		name       string
		compat     string
		model      string
		goarch     string
		wantID     string
		wantFamily string
		wantUART   string
		wantI2C    string
		wantOTA    string
	}{
		{
			name:       "NanoPi NEO (H3 ARMv7)",
			compat:     "friendlyarm,nanopi-neo,allwinner,sun8i-h3",
			model:      "FriendlyARM NanoPi NEO",
			goarch:     "arm",
			wantID:     "nanopi-neo",
			wantFamily: "nanopi",
			wantUART:   "/dev/ttyS1",
			wantI2C:    "/dev/i2c-0",
			wantOTA:    "v2-nanopi-armv7-ota",
		},
		{
			name:       "NanoPi NEO Air (H3 ARMv7 + AP6212 Wi-Fi)",
			compat:     "friendlyarm,nanopi-neo-air,allwinner,sun8i-h3",
			model:      "FriendlyARM NanoPi NEO Air",
			goarch:     "arm",
			wantID:     "nanopi-neo-air",
			wantFamily: "nanopi",
			wantUART:   "/dev/ttyS1",
			wantI2C:    "/dev/i2c-0",
			wantOTA:    "v2-nanopi-armv7-ota",
		},
		{
			name:       "NanoPi NEO2 (H5 ARM64)",
			compat:     "friendlyarm,nanopi-neo2,allwinner,sun50i-h5",
			model:      "FriendlyARM NanoPi NEO 2",
			goarch:     "arm64",
			wantID:     "nanopi-neo2",
			wantFamily: "nanopi",
			wantUART:   "/dev/ttyS1",
			wantI2C:    "/dev/i2c-0",
			wantOTA:    "v2-nanopi-arm64-ota",
		},
		{
			name:       "NanoPi NEO Plus2 (H5 ARM64 + AP6212 Wi-Fi)",
			compat:     "friendlyarm,nanopi-neo-plus2,allwinner,sun50i-h5",
			model:      "FriendlyARM NanoPi NEO Plus2",
			goarch:     "arm64",
			wantID:     "nanopi-neo-plus2",
			wantFamily: "nanopi",
			wantUART:   "/dev/ttyS1",
			wantI2C:    "/dev/i2c-0",
			wantOTA:    "v2-nanopi-arm64-ota",
		},
		{
			name:       "Generic FriendlyARM NanoPi (ARM64 fallback)",
			compat:     "friendlyarm,nanopi-m1-plus,allwinner,sun50i-h5",
			model:      "FriendlyARM NanoPi",
			goarch:     "arm64",
			wantID:     "nanopi-generic",
			wantFamily: "nanopi",
			wantUART:   "/dev/ttyS1",
			wantI2C:    "/dev/i2c-0",
			wantOTA:    "v2-nanopi-arm64-ota",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := detectBoardProfile(tc.compat, tc.model, tc.goarch)
			if p.ID != tc.wantID {
				t.Fatalf("ID = %q, want %q", p.ID, tc.wantID)
			}
			if p.Family != tc.wantFamily {
				t.Fatalf("Family = %q, want %q", p.Family, tc.wantFamily)
			}
			if p.DefaultModemPort != tc.wantUART {
				t.Fatalf("DefaultModemPort = %q, want %q", p.DefaultModemPort, tc.wantUART)
			}
			if len(p.I2CCandidates) == 0 || p.I2CCandidates[0] != tc.wantI2C {
				t.Fatalf("I2CCandidates = %v, want first %q", p.I2CCandidates, tc.wantI2C)
			}
			if p.OTAChannel != tc.wantOTA {
				t.Fatalf("OTAChannel = %q, want %q", p.OTAChannel, tc.wantOTA)
			}
			hasTTY2 := false
			for _, cand := range p.ModemCandidates {
				if cand == "/dev/ttyS2" {
					hasTTY2 = true
					break
				}
			}
			if !hasTTY2 {
				t.Fatalf("ModemCandidates = %v, expected /dev/ttyS2 for STM32-DVM-NanoPi", p.ModemCandidates)
			}
		})
	}
}

func TestNanoPiUART2ModemSerialGuard(t *testing.T) {
	if !isBoardModemSerialPort("/dev/ttyS2") {
		t.Fatalf("expected /dev/ttyS2 (NanoPi UART2 / STM32-DVM) to be protected as a board modem UART")
	}
}

func TestNanoPiOTAChannelIsolation(t *testing.T) {
	tmp := t.TempDir()
	origChan := otaChannelFile
	origMan := otaManifestFile
	t.Cleanup(func() {
		otaChannelFile = origChan
		otaManifestFile = origMan
	})

	otaChannelFile = filepath.Join(tmp, "ota-channel")
	otaManifestFile = filepath.Join(tmp, "ota-manifest-url")
	t.Setenv("PU2PNY_OTA_MANIFEST_URL", "")

	for _, ch := range []string{"v2-nanopi-armv7-ota", "v2-nanopi-arm64-ota"} {
		if err := os.WriteFile(otaChannelFile, []byte(ch+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		got := resolveOTAManifestURL()
		want := "https://github.com/PU2PNY/PU2PNY-V2/releases/download/" + ch + "/manifest.json"
		if got != want {
			t.Fatalf("resolveOTAManifestURL() = %q, want %q", got, want)
		}
	}
}
