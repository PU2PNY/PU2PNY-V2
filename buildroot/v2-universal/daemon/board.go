package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// BoardProfile describes hardware-specific serial, I2C, Wi-Fi, LED, and OTA defaults
// for Raspberry Pi, Orange Pi, and NanoPi hotspot boards.
type BoardProfile struct {
	ID               string
	Family           string   // "raspberrypi", "orangepi", or "nanopi"
	Label            string
	DefaultModemPort string
	ModemCandidates  []string
	I2CCandidates    []string
	I2CModules       []string
	WiFiModules      []string
	OTAChannel       string
}

var (
	boardCompatFile  = "/proc/device-tree/compatible"
	boardModelFile   = "/proc/device-tree/model"
	otaChannelFile   = "/etc/pu2pny/ota-channel"
	otaManifestFile  = "/etc/pu2pny/ota-manifest-url"
)

func boardCompatible() string {
	for _, p := range []string{boardCompatFile, "/sys/firmware/devicetree/base/compatible"} {
		if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
			// Device tree compatible strings are NUL-separated; join with commas for clean matching.
			parts := strings.Split(string(b), "\x00")
			clean := make([]string, 0, len(parts))
			for _, s := range parts {
				s = strings.TrimSpace(s)
				if s != "" {
					clean = append(clean, s)
				}
			}
			if len(clean) > 0 {
				return strings.Join(clean, ",")
			}
		}
	}
	return ""
}

func detectBoardProfile(compatible, model, goarch string) BoardProfile {
	low := strings.ToLower(compatible + " " + model)

	switch {
	case strings.Contains(low, "nanopi-neo-plus2") || strings.Contains(low, "nanopi neo plus2"):
		return BoardProfile{
			ID:               "nanopi-neo-plus2",
			Family:           "nanopi",
			Label:            "NanoPi NEO Plus2 (H5)",
			DefaultModemPort: "/dev/ttyS1",
			ModemCandidates:  []string{"/dev/serial0", "/dev/ttyS1", "/dev/ttyS2", "/dev/ttyACM0", "/dev/ttyUSB0"},
			I2CCandidates:    []string{"/dev/i2c-0", "/dev/i2c-1"},
			I2CModules:       []string{"i2c-mv64xxx", "i2c-dev"},
			WiFiModules:      []string{"brcmfmac"},
			OTAChannel:       "v2-nanopi-arm64-ota",
		}
	case strings.Contains(low, "nanopi-neo-air") || strings.Contains(low, "nanopi neo air"):
		return BoardProfile{
			ID:               "nanopi-neo-air",
			Family:           "nanopi",
			Label:            "NanoPi NEO Air (H3)",
			DefaultModemPort: "/dev/ttyS1",
			ModemCandidates:  []string{"/dev/serial0", "/dev/ttyS1", "/dev/ttyS2", "/dev/ttyACM0", "/dev/ttyUSB0"},
			I2CCandidates:    []string{"/dev/i2c-0", "/dev/i2c-1"},
			I2CModules:       []string{"i2c-mv64xxx", "i2c-dev"},
			WiFiModules:      []string{"brcmfmac"},
			OTAChannel:       "v2-nanopi-armv7-ota",
		}
	case strings.Contains(low, "nanopi-neo2") || strings.Contains(low, "nanopi neo 2") || strings.Contains(low, "nanopi neo2"):
		return BoardProfile{
			ID:               "nanopi-neo2",
			Family:           "nanopi",
			Label:            "NanoPi NEO2 (H5)",
			DefaultModemPort: "/dev/ttyS1",
			ModemCandidates:  []string{"/dev/serial0", "/dev/ttyS1", "/dev/ttyS2", "/dev/ttyACM0", "/dev/ttyUSB0"},
			I2CCandidates:    []string{"/dev/i2c-0", "/dev/i2c-1"},
			I2CModules:       []string{"i2c-mv64xxx", "i2c-dev"},
			WiFiModules:      []string{"rtl8xxxu", "rt2800usb", "mt7601u"},
			OTAChannel:       "v2-nanopi-arm64-ota",
		}
	case strings.Contains(low, "nanopi-neo") || strings.Contains(low, "nanopi neo"):
		return BoardProfile{
			ID:               "nanopi-neo",
			Family:           "nanopi",
			Label:            "NanoPi NEO (H3)",
			DefaultModemPort: "/dev/ttyS1",
			ModemCandidates:  []string{"/dev/serial0", "/dev/ttyS1", "/dev/ttyS2", "/dev/ttyACM0", "/dev/ttyUSB0"},
			I2CCandidates:    []string{"/dev/i2c-0", "/dev/i2c-1"},
			I2CModules:       []string{"i2c-mv64xxx", "i2c-dev"},
			WiFiModules:      []string{"rtl8xxxu", "rt2800usb", "mt7601u"},
			OTAChannel:       "v2-nanopi-armv7-ota",
		}
	case strings.Contains(low, "nanopi") || strings.Contains(low, "friendlyarm"):
		otaChan := "v2-nanopi-armv7-ota"
		if goarch == "arm64" {
			otaChan = "v2-nanopi-arm64-ota"
		}
		return BoardProfile{
			ID:               "nanopi-generic",
			Family:           "nanopi",
			Label:            "NanoPi (FriendlyARM)",
			DefaultModemPort: "/dev/ttyS1",
			ModemCandidates:  []string{"/dev/serial0", "/dev/ttyS1", "/dev/ttyS2", "/dev/ttyACM0", "/dev/ttyUSB0"},
			I2CCandidates:    []string{"/dev/i2c-0", "/dev/i2c-1"},
			I2CModules:       []string{"i2c-mv64xxx", "i2c-dev"},
			WiFiModules:      []string{"brcmfmac", "rtl8xxxu", "rt2800usb", "mt7601u"},
			OTAChannel:       otaChan,
		}
	case strings.Contains(low, "orangepi-zero2w") || strings.Contains(low, "orange pi zero 2w") || strings.Contains(low, "orangepi zero 2w") || strings.Contains(low, "orangepi zero2w"):
		return BoardProfile{
			ID:               "orangepi-zero2w",
			Family:           "orangepi",
			Label:            "Orange Pi Zero 2W (H618)",
			DefaultModemPort: "/dev/ttyS0",
			ModemCandidates:  []string{"/dev/serial0", "/dev/ttyS0", "/dev/ttyS5", "/dev/ttyACM0", "/dev/ttyUSB0"},
			I2CCandidates:    []string{"/dev/i2c-1", "/dev/i2c-0", "/dev/i2c-2"},
			I2CModules:       []string{"i2c-mv64xxx", "i2c-dev"},
			WiFiModules:      []string{"uwe5622_bsp_sdio", "sprdwl_ng"},
			OTAChannel:       "v2-orangepi-arm64-ota",
		}
	case strings.Contains(low, "orangepi-zero3") || strings.Contains(low, "orange pi zero 3") || strings.Contains(low, "orangepi zero3"):
		return BoardProfile{
			ID:               "orangepi-zero3",
			Family:           "orangepi",
			Label:            "Orange Pi Zero 3 (H618)",
			DefaultModemPort: "/dev/ttyS5",
			ModemCandidates:  []string{"/dev/serial0", "/dev/ttyS5", "/dev/ttyS2", "/dev/ttyACM0", "/dev/ttyUSB0"},
			I2CCandidates:    []string{"/dev/i2c-3", "/dev/i2c-1", "/dev/i2c-0"},
			I2CModules:       []string{"i2c-mv64xxx", "i2c-dev"},
			WiFiModules:      []string{"uwe5622_bsp_sdio", "sprdwl_ng"},
			OTAChannel:       "v2-orangepi-arm64-ota",
		}
	case strings.Contains(low, "orangepi-zero2") || strings.Contains(low, "orange pi zero 2"):
		return BoardProfile{
			ID:               "orangepi-zero2",
			Family:           "orangepi",
			Label:            "Orange Pi Zero 2 (H616)",
			DefaultModemPort: "/dev/ttyS5",
			ModemCandidates:  []string{"/dev/serial0", "/dev/ttyS5", "/dev/ttyS1", "/dev/ttyACM0", "/dev/ttyUSB0"},
			I2CCandidates:    []string{"/dev/i2c-3", "/dev/i2c-1", "/dev/i2c-0"},
			I2CModules:       []string{"i2c-mv64xxx", "i2c-dev"},
			WiFiModules:      []string{"uwe5622_bsp_sdio", "sprdwl_ng"},
			OTAChannel:       "v2-orangepi-arm64-ota",
		}
	case strings.Contains(low, "orangepi-zero") || strings.Contains(low, "orange pi zero"):
		return BoardProfile{
			ID:               "orangepi-zero",
			Family:           "orangepi",
			Label:            "Orange Pi Zero / LTS (H2+)",
			DefaultModemPort: "/dev/ttyS1",
			ModemCandidates:  []string{"/dev/serial0", "/dev/ttyS1", "/dev/ttyS2", "/dev/ttyACM0", "/dev/ttyUSB0"},
			I2CCandidates:    []string{"/dev/i2c-0", "/dev/i2c-1"},
			I2CModules:       []string{"i2c-mv64xxx", "i2c-dev"},
			WiFiModules:      []string{"xradio_wlan"},
			OTAChannel:       "v2-orangepi-armv7-ota",
		}
	case strings.Contains(low, "orangepi") || strings.Contains(low, "allwinner,sun"):
		otaChan := "v2-orangepi-armv7-ota"
		if goarch == "arm64" {
			otaChan = "v2-orangepi-arm64-ota"
		}
		return BoardProfile{
			ID:               "orangepi-generic",
			Family:           "orangepi",
			Label:            "Orange Pi (Allwinner)",
			DefaultModemPort: "/dev/ttyS1",
			ModemCandidates:  []string{"/dev/serial0", "/dev/ttyS1", "/dev/ttyS5", "/dev/ttyS2", "/dev/ttyACM0", "/dev/ttyUSB0"},
			I2CCandidates:    []string{"/dev/i2c-0", "/dev/i2c-1", "/dev/i2c-3"},
			I2CModules:       []string{"i2c-mv64xxx", "i2c-dev"},
			WiFiModules:      []string{"xradio_wlan", "sprdwl_ng"},
			OTAChannel:       otaChan,
		}
	default:
		return BoardProfile{
			ID:               "raspberrypi",
			Family:           "raspberrypi",
			Label:            "Raspberry Pi",
			DefaultModemPort: "/dev/ttyAMA0",
			ModemCandidates:  []string{"/dev/serial0", "/dev/ttyAMA0", "/dev/ttyACM0", "/dev/ttyUSB0"},
			I2CCandidates:    []string{"/dev/i2c-1", "/dev/i2c-0"},
			I2CModules:       []string{"i2c-bcm2835", "i2c-bcm2708", "i2c-dev"},
			WiFiModules:      []string{"brcmfmac"},
			OTAChannel:       "v2-universal-ota",
		}
	}
}

func currentBoardProfile() BoardProfile {
	return detectBoardProfile(boardCompatible(), raspberryModel(), runtime.GOARCH)
}

func isBoardModemSerialPort(port string) bool {
	p := strings.TrimSpace(port)
	switch p {
	case "", "modem", "/dev/serial0", "/dev/ttyAMA0", "/dev/ttyS0", "/dev/ttyS1", "/dev/ttyS2", "/dev/ttyS5":
		return true
	}
	return p == detectModemPortPath()
}

// detectI2CBus returns the active Linux I2C device path and numeric bus ID (e.g. "/dev/i2c-0", "0").
func detectI2CBus() (string, string) {
	if envBus := strings.TrimSpace(os.Getenv("PU2PNY_I2C_DEV")); envBus != "" {
		if num := strings.TrimPrefix(filepath.Base(envBus), "i2c-"); num != "" && num != filepath.Base(envBus) {
			return envBus, num
		}
	}
	prof := currentBoardProfile()
	for _, dev := range prof.I2CCandidates {
		if _, err := os.Stat(dev); err == nil {
			num := strings.TrimPrefix(filepath.Base(dev), "i2c-")
			return dev, num
		}
	}
	if len(prof.I2CCandidates) > 0 {
		dev := prof.I2CCandidates[0]
		return dev, strings.TrimPrefix(filepath.Base(dev), "i2c-")
	}
	return "/dev/i2c-1", "1"
}

// resolveOTAManifestURL determines the architecture/board-appropriate OTA manifest URL.
func resolveOTAManifestURL() string {
	if u := strings.TrimSpace(os.Getenv("PU2PNY_OTA_MANIFEST_URL")); u != "" {
		return u
	}
	if u := strings.TrimSpace(readFile(otaManifestFile)); u != "" {
		return u
	}
	if ch := strings.TrimSpace(readFile(otaChannelFile)); ch != "" {
		return "https://github.com/PU2PNY/PU2PNY-V2/releases/download/" + ch + "/manifest.json"
	}
	prof := currentBoardProfile()
	if prof.OTAChannel != "" {
		return "https://github.com/PU2PNY/PU2PNY-V2/releases/download/" + prof.OTAChannel + "/manifest.json"
	}
	return "https://github.com/PU2PNY/PU2PNY-V2/releases/download/v2-universal-ota/manifest.json"
}
