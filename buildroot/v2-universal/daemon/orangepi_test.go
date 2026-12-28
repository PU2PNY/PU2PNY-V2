package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOrangePiBoardProfiles(t *testing.T) {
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
			name:       "Orange Pi Zero LTS (H2+)",
			compat:     "xunlong,orangepi-zero,allwinner,sun8i-h2-plus",
			model:      "Xunlong Orange Pi Zero",
			goarch:     "arm",
			wantID:     "orangepi-zero",
			wantFamily: "orangepi",
			wantUART:   "/dev/ttyS1",
			wantI2C:    "/dev/i2c-0",
			wantOTA:    "v2-orangepi-armv7-ota",
		},
		{
			name:       "Orange Pi Zero 2W (H618)",
			compat:     "xunlong,orangepi-zero2w,allwinner,sun50i-h618",
			model:      "OrangePi Zero 2W",
			goarch:     "arm64",
			wantID:     "orangepi-zero2w",
			wantFamily: "orangepi",
			wantUART:   "/dev/ttyS0",
			wantI2C:    "/dev/i2c-1",
			wantOTA:    "v2-orangepi-arm64-ota",
		},
		{
			name:       "Orange Pi Zero 3 (H618)",
			compat:     "xunlong,orangepi-zero3,allwinner,sun50i-h618",
			model:      "OrangePi Zero3",
			goarch:     "arm64",
			wantID:     "orangepi-zero3",
			wantFamily: "orangepi",
			wantUART:   "/dev/ttyS5",
			wantI2C:    "/dev/i2c-3",
			wantOTA:    "v2-orangepi-arm64-ota",
		},
		{
			name:       "Raspberry Pi Zero 2 W",
			compat:     "raspberrypi,model-zero-2-w,brcm,bcm2837",
			model:      "Raspberry Pi Zero 2 W Rev 1.0",
			goarch:     "arm",
			wantID:     "raspberrypi",
			wantFamily: "raspberrypi",
			wantUART:   "/dev/ttyAMA0",
			wantI2C:    "/dev/i2c-1",
			wantOTA:    "v2-universal-ota",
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
		})
	}
}

func TestOrangePiModemSerialGuard(t *testing.T) {
	for _, port := range []string{"/dev/serial0", "/dev/ttyAMA0", "/dev/ttyS0", "/dev/ttyS1", "/dev/ttyS5", "modem", ""} {
		if !isBoardModemSerialPort(port) {
			t.Fatalf("expected %q to be protected as a board modem UART", port)
		}
	}
	if isBoardModemSerialPort("/dev/ttyUSB0") {
		t.Fatalf("/dev/ttyUSB0 dedicated Nextion adapter must not be treated as modem UART")
	}
}

func TestResolveOTAManifestURLFromChannelFile(t *testing.T) {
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

	if err := os.WriteFile(otaChannelFile, []byte("v2-orangepi-armv7-ota\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := resolveOTAManifestURL()
	want := "https://github.com/PU2PNY/PU2PNY-V2/releases/download/v2-orangepi-armv7-ota/manifest.json"
	if got != want {
		t.Fatalf("resolveOTAManifestURL() = %q, want %q", got, want)
	}

	if err := os.WriteFile(otaManifestFile, []byte("https://example.invalid/custom.json\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resolveOTAManifestURL(); !strings.Contains(got, "example.invalid/custom.json") {
		t.Fatalf("expected explicit manifest file override, got %q", got)
	}
}

func TestDetectI2CBusEnvOverride(t *testing.T) {
	t.Setenv("PU2PNY_I2C_DEV", "/dev/i2c-0")
	dev, num := detectI2CBus()
	if dev != "/dev/i2c-0" || num != "0" {
		t.Fatalf("detectI2CBus() = (%q, %q), want (/dev/i2c-0, 0)", dev, num)
	}
}
