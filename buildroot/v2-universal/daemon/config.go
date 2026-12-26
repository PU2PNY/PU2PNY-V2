package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Complete MMDVM-Host + Gateway configuration generator for PU2PNY-V2 Universal.
// Strictly matches upstream g4klx/MMDVM-Host (590c531391...), g4klx gateways,
// and F4FXL/DStarGateway INI/CFG schemas.

const (
	modemBaud = 115200
)

type ProtocolProfile struct {
	Protocol       string `json:"protocol"`
	RXHz           int64  `json:"rx_hz"`
	TXHz           int64  `json:"tx_hz"`
	UseMode        string `json:"use_mode"` // hotspot (simplex) or repeater (duplex)
	ServerName     string `json:"server_name"`
	ServerAddress  string `json:"server_address"`
	ServerPort     int    `json:"server_port"`
	ServerPassword string `json:"server_password,omitempty"`
	NetworkKind    string `json:"network_kind"` // BrandMeister, TGIF, DMR+, XLX, YSF, DG-ID, D-Star, P25, NXDN, DAPNET, M17, FM
	Module         string `json:"module,omitempty"`
	DStarLocalMod  string `json:"dstar_local_module,omitempty"`
	ColorCode      int    `json:"color_code,omitempty"`
	DMRSlot        string `json:"dmr_slot,omitempty"`
	ESSID          string `json:"essid,omitempty"`
	DGID           int    `json:"dgid,omitempty"`
	NAC            int    `json:"nac,omitempty"`
	RAN            int    `json:"ran,omitempty"`
	TalkerAlias    bool   `json:"talker_alias"`
}

type Config struct {
	Callsign       string                     `json:"callsign"`
	OperatorName   string                     `json:"operator_name,omitempty"`
	DMRID          string                     `json:"dmr_id"`
	Protocol       string                     `json:"protocol"`
	ServerName     string                     `json:"server_name"`
	ServerAddress  string                     `json:"server_address"`
	ServerPort     int                        `json:"server_port"`
	ServerPassword string                     `json:"server_password,omitempty"`
	NetworkKind    string                     `json:"network_kind"`
	Module         string                     `json:"module,omitempty"`
	DStarLocalMod  string                     `json:"dstar_local_module,omitempty"`
	ColorCode      int                        `json:"color_code"`
	DMRSlot        string                     `json:"dmr_slot"`
	ESSID          string                     `json:"essid,omitempty"`
	DGID           int                        `json:"dgid,omitempty"`
	NAC            int                        `json:"nac,omitempty"`
	RAN            int                        `json:"ran,omitempty"`
	RXHz           int64                      `json:"rx_hz"`
	TXHz           int64                      `json:"tx_hz"`
	UseMode        string                     `json:"use_mode"`
	Public         bool                       `json:"public"` // false => SelfOnly=1 (private)
	RXOffset       int                        `json:"rx_offset"`
	TXOffset       int                        `json:"tx_offset"`
	RFLevel        int                        `json:"rf_level"`
	RXLevel        int                        `json:"rx_level"`
	TXLevel        int                        `json:"tx_level"`
	DMRJitter      int                        `json:"dmr_jitter,omitempty"` // Network buffer ms (180..600, default 360)
	TXInvert       int                        `json:"tx_invert"`
	RXInvert       int                        `json:"rx_invert"`
	PTTInvert      int                        `json:"ptt_invert"`
	ModemPort      string                     `json:"modem_port,omitempty"`
	TalkerAlias    bool                       `json:"talker_alias"`
	Latitude       float64                    `json:"latitude,omitempty"`
	Longitude      float64                    `json:"longitude,omitempty"`
	Location       string                     `json:"location,omitempty"`
	Profiles       map[string]ProtocolProfile `json:"profiles,omitempty"`
}

var (
	cfgMu      sync.Mutex
	callsignRx = regexp.MustCompile(`^[A-Z0-9/\-]{3,16}$`)
	dmrRx      = regexp.MustCompile(`^[0-9]{4,9}$`)
)

var supportedProtocols = map[string]bool{
	"DMR":    true,
	"DSTAR":  true,
	"YSF":    true,
	"P25":    true,
	"NXDN":   true,
	"POCSAG": true,
	"FM":     true,
	"M17":    true,
}

func configPath() string { return setupStatePath("config.json") }

func defaultConfig() Config {
	return Config{
		DMRSlot:       "2",
		UseMode:       "hotspot",
		ColorCode:     1,
		DStarLocalMod: "B",
		NAC:           293,
		RAN:           1,
		Public:        true,
		RFLevel:       100,
		RXLevel:       50,
		TXLevel:       50,
		DMRJitter:     360,
		TXInvert:      1,
		TalkerAlias:   true,
		Profiles:      map[string]ProtocolProfile{},
	}
}

func loadConfig() Config {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	c := defaultConfig()
	if b, err := os.ReadFile(configPath()); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	if c.DMRSlot == "" {
		c.DMRSlot = "2"
	}
	if c.UseMode == "" {
		c.UseMode = "hotspot"
	}
	if c.DStarLocalMod == "" {
		c.DStarLocalMod = "B"
	}
	if c.NAC <= 0 {
		c.NAC = 293
	}
	if c.RAN <= 0 {
		c.RAN = 1
	}
	if c.RFLevel <= 0 || c.RFLevel > 100 {
		c.RFLevel = 100
	}
	if c.RXLevel <= 0 || c.RXLevel > 100 {
		c.RXLevel = 50
	}
	if c.TXLevel <= 0 || c.TXLevel > 100 {
		c.TXLevel = 50
	}
	if c.DMRJitter < 180 || c.DMRJitter > 600 {
		c.DMRJitter = 360
	}
	if c.Profiles == nil {
		c.Profiles = map[string]ProtocolProfile{}
	}
	return c
}

func saveConfig(c Config) error {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if err := os.MkdirAll(setupDataDir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := configPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, configPath()); err != nil {
		return err
	}
	return writeAllRadioConfigs(c)
}

func configAsMap() map[string]any {
	c := loadConfig()
	return map[string]any{
		"callsign":           c.Callsign,
		"operator_name":      c.OperatorName,
		"dmr_id":             c.DMRID,
		"protocol":           c.Protocol,
		"server_name":        c.ServerName,
		"server_address":     c.ServerAddress,
		"server_port":        c.ServerPort,
		"password_set":       c.ServerPassword != "",
		"network_kind":       c.NetworkKind,
		"module":             c.Module,
		"dstar_local_module": nonEmpty(c.DStarLocalMod, "B"),
		"color_code":         c.ColorCode,
		"dmr_slot":           c.DMRSlot,
		"essid":              c.ESSID,
		"dgid":               c.DGID,
		"nac":                nonZeroInt(c.NAC, 293),
		"ran":                nonZeroInt(c.RAN, 1),
		"rx_hz":              c.RXHz,
		"tx_hz":              c.TXHz,
		"use_mode":           c.UseMode,
		"public":             c.Public,
		"rx_offset":          c.RXOffset,
		"tx_offset":          c.TXOffset,
		"rf_level":           c.RFLevel,
		"rx_level":           c.RXLevel,
		"tx_level":           c.TXLevel,
		"dmr_jitter":         c.DMRJitter,
		"modem_port":         effectiveModemPort(c),
		"talker_alias":       c.TalkerAlias,
	}
}

func effectiveModemPort(c Config) string {
	if strings.TrimSpace(c.ModemPort) != "" {
		return strings.TrimSpace(c.ModemPort)
	}
	return detectModemPortPath()
}

func protoOn(active, want string) int {
	if strings.EqualFold(active, want) {
		return 1
	}
	return 0
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func cleanFlagFiles() {
	for _, f := range []string{
		"enable.dmr", "enable.ysf", "enable.dgid", "enable.dstar",
		"enable.p25", "enable.nxdn", "enable.pocsag", "enable.m17",
		"enable.fm", "enable.aprsgw",
	} {
		_ = os.Remove(filepath.Join(mmdvmDir, f))
	}
}

func touchFlag(name string) {
	_ = os.WriteFile(filepath.Join(mmdvmDir, name), []byte("1\n"), 0o644)
}

// renderMMDVMHostINI produces a strictly upstream-compliant g4klx/MMDVM-Host.ini.
func renderMMDVMHostINI(c Config) string {
	cs := c.Callsign
	if cs == "" {
		cs = "N0CALL"
	}
	id := c.DMRID
	if id == "" {
		id = "0000000"
	}
	duplex := 0
	if strings.EqualFold(c.UseMode, "repeater") {
		duplex = 1
	}
	selfOnly := boolInt(!c.Public)
	rxHz := c.RXHz
	if rxHz == 0 {
		rxHz = 433500000
	}
	txHz := c.TXHz
	if txHz == 0 {
		txHz = rxHz
	}
	ccVal := c.ColorCode
	if ccVal < 0 || ccVal > 15 {
		ccVal = 1
	}
	mod := strings.ToUpper(strings.TrimSpace(c.DStarLocalMod))
	if mod == "" {
		mod = "B"
	}
	nacVal := nonZeroInt(c.NAC, 293)
	ranVal := nonZeroInt(c.RAN, 1)
	port := effectiveModemPort(c)
	slot1 := 1
	slot2 := 1
	if duplex == 0 {
		if c.DMRSlot == "1" {
			slot1, slot2 = 1, 0
		} else {
			slot1, slot2 = 0, 1
		}
	}

	return fmt.Sprintf(`[General]
Callsign=%s
Id=%s
Timeout=180
Duplex=%d
RFModeHang=10
NetModeHang=3
Daemon=0

[Log]
MQTTLevel=1
DisplayLevel=1

[MQTT]
Host=127.0.0.1
Port=1883
Auth=0
Keepalive=60
Name=host

[CW Id]
Enable=1
Time=60
Callsign=%s

[Modem]
Protocol=uart
UARTPort=%s
UARTSpeed=%d
RXFrequency=%d
TXFrequency=%d
TXInvert=%d
RXInvert=%d
PTTInvert=%d
TXDelay=100
RXOffset=%d
TXOffset=%d
DMRDelay=0
RXLevel=%d
TXLevel=%d
RFLevel=%d
TXDCOffset=0
RXDCOffset=0
UseCOSAsLockout=0
Trace=0
Debug=0

[Transparent Data]
Enable=%d
RemoteAddress=127.0.0.1
RemotePort=40094
LocalPort=40095
SendFrameType=1

[D-Star]
Enable=%d
Module=%s
SelfOnly=%d
AckReply=1
AckTime=750
ErrorReply=1
RemoteGateway=0

[DMR]
Enable=%d
Beacons=0
ColorCode=%d
SelfOnly=%d
EmbeddedLCOnly=0
DumpTAData=%d
CallHang=3
TXHang=4
Protect=0

[DMR Trunking]
Enable=0

[System Fusion]
Enable=%d
LowDeviation=0
SelfOnly=%d
TXHang=4
RemoteGateway=0

[P25]
Enable=%d
NAC=%d
SelfOnly=%d
OverrideUIDCheck=0
RemoteGateway=0
TXHang=5

[NXDN]
Enable=%d
RAN=%d
SelfOnly=%d
RemoteGateway=0
TXHang=5

[POCSAG]
Enable=%d
Frequency=%d

[FM]
Enable=%d
Callsign=%s
CTCSSFrequency=88.4
AccessMode=1
LinkMode=0

[M17]
Enable=%d
CAN=0
SelfOnly=%d
TXHang=5

[D-Star Network]
Enable=%d
LocalAddress=127.0.0.1
LocalPort=20011
GatewayAddress=127.0.0.1
GatewayPort=20010
Debug=0

[DMR Network]
Enable=%d
LocalAddress=127.0.0.1
LocalPort=62032
GatewayAddress=127.0.0.1
GatewayPort=62031
Jitter=%d
Slot1=%d
Slot2=%d
Debug=0

[System Fusion Network]
Enable=%d
LocalAddress=127.0.0.1
LocalPort=3200
GatewayAddress=127.0.0.1
GatewayPort=4200
Debug=0

[P25 Network]
Enable=%d
LocalAddress=127.0.0.1
LocalPort=32010
GatewayAddress=127.0.0.1
GatewayPort=42020
Debug=0

[NXDN Network]
Enable=%d
Protocol=Icom
LocalAddress=127.0.0.1
LocalPort=14021
GatewayAddress=127.0.0.1
GatewayPort=14020
Debug=0

[POCSAG Network]
Enable=%d
LocalAddress=127.0.0.1
LocalPort=3800
GatewayAddress=127.0.0.1
GatewayPort=4800
Debug=0

[FM Network]
Enable=%d
LocalAddress=127.0.0.1
LocalPort=3810
GatewayAddress=127.0.0.1
GatewayPort=4810
Debug=0

[M17 Network]
Enable=%d
LocalAddress=127.0.0.1
LocalPort=17011
GatewayAddress=127.0.0.1
GatewayPort=17010
Debug=0

[DMR Id Lookup]
File=%s
Time=24

[Lock File]
Enable=0

[Remote Control]
Enable=1
Address=127.0.0.1
Port=7642
`,
		cs, id, duplex,
		cs,
		port, modemBaud, rxHz, txHz,
		c.TXInvert, c.RXInvert, c.PTTInvert,
		c.RXOffset, c.TXOffset,
		c.RXLevel, c.TXLevel, c.RFLevel,
		boolInt(nextionNeedsTransparentData(loadDisplayConfig())),
		protoOn(c.Protocol, "DSTAR"), mod, selfOnly,
		protoOn(c.Protocol, "DMR"), ccVal, selfOnly, boolInt(c.TalkerAlias),
		protoOn(c.Protocol, "YSF"), selfOnly,
		protoOn(c.Protocol, "P25"), nacVal, selfOnly,
		protoOn(c.Protocol, "NXDN"), ranVal, selfOnly,
		protoOn(c.Protocol, "POCSAG"), txHz,
		protoOn(c.Protocol, "FM"), cs,
		protoOn(c.Protocol, "M17"), selfOnly,
		protoOn(c.Protocol, "DSTAR"),
		protoOn(c.Protocol, "DMR"), nonZeroInt(c.DMRJitter, 360), slot1, slot2,
		protoOn(c.Protocol, "YSF"),
		protoOn(c.Protocol, "P25"),
		protoOn(c.Protocol, "NXDN"),
		protoOn(c.Protocol, "POCSAG"),
		protoOn(c.Protocol, "FM"),
		protoOn(c.Protocol, "M17"),
		filepath.Join(hostsDataDir(), "DMRIds.dat"),
	)
}

func writeAllRadioConfigs(c Config) error {
	ensureHostsSeeded()
	if err := os.MkdirAll(mmdvmDir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(mmdvmDir, "MMDVM-Host.ini"), []byte(renderMMDVMHostINI(c)), 0o644); err != nil {
		return err
	}
	cleanFlagFiles()
	// Always keep display configs synced regardless of protocol state
	defer func() {
		_ = writeDisplayConfigsWithConfig(loadDisplayConfig(), c)
		publishDisplayInfoMQTTWithConfig(c)
	}()

	proto := strings.ToUpper(strings.TrimSpace(c.Protocol))
	if proto == "" {
		return nil
	}
	isXLX := strings.EqualFold(c.NetworkKind, "XLX") || strings.HasPrefix(strings.ToUpper(strings.TrimSpace(c.ServerName)), "XLX")
	if proto != "DSTAR" && !isXLX && (c.ServerAddress == "" || c.ServerPort == 0) {
		return nil
	}

	switch proto {
	case "DMR":
		if err := writeDMRGatewayINI(c); err != nil {
			return err
		}
		touchFlag("enable.dmr")
	case "YSF":
		if strings.EqualFold(c.NetworkKind, "DG-ID") {
			if err := writeDGIdGatewayINI(c); err != nil {
				return err
			}
			touchFlag("enable.dgid")
		} else {
			if err := writeYSFGatewayINI(c); err != nil {
				return err
			}
			touchFlag("enable.ysf")
		}
	case "DSTAR":
		if err := writeDStarGatewayCFG(c); err != nil {
			return err
		}
		touchFlag("enable.dstar")
	case "P25":
		if err := writeP25GatewayINI(c); err != nil {
			return err
		}
		touchFlag("enable.p25")
	case "NXDN":
		if err := writeNXDNGatewayINI(c); err != nil {
			return err
		}
		touchFlag("enable.nxdn")
	case "POCSAG":
		if err := writeDAPNETGatewayINI(c); err != nil {
			return err
		}
		touchFlag("enable.pocsag")
	case "M17":
		if err := writeM17GatewayINI(c); err != nil {
			return err
		}
		touchFlag("enable.m17")
	case "FM":
		if err := writeFMGatewayINI(c); err != nil {
			return err
		}
		touchFlag("enable.fm")
	}

	return nil
}

func writeDMRGatewayINI(c Config) error {
	baseID := strings.TrimSpace(c.DMRID)
	if baseID == "" {
		baseID = "0000000"
	}
	netID := baseID
	isXLX := strings.EqualFold(c.NetworkKind, "XLX") || strings.HasPrefix(strings.ToUpper(strings.TrimSpace(c.ServerName)), "XLX")
	// Only append 2-digit ESSID when operator entered a 7-digit base DMR ID (avoid 11-digit login rejection)
	if len(netID) == 7 && len(c.ESSID) == 2 && !isXLX {
		netID = netID + c.ESSID
	}
	pw := c.ServerPassword
	if pw == "" {
		pw = "passw0rd"
	}
	name := nonEmpty(c.ServerName, "DMR_Network_1")
	cs := nonEmpty(c.Callsign, "N0CALL")
	duplex := 0
	if strings.EqualFold(c.UseMode, "repeater") {
		duplex = 1
	}
	slot1, slot2 := 1, 1
	xlxSlot := 2
	if duplex == 0 {
		if c.DMRSlot == "1" {
			slot1, slot2, xlxSlot = 1, 0, 1
		} else {
			slot1, slot2, xlxSlot = 0, 1, 2
		}
	}
	ccVal := c.ColorCode
	if ccVal < 0 || ccVal > 15 {
		ccVal = 1
	}
	xlxStartup := "026"
	if m := digitsRx.FindString(name); m != "" {
		if len(m) > 3 {
			m = m[len(m)-3:]
		}
		for len(m) < 3 {
			m = "0" + m
		}
		xlxStartup = m
	}
	xlxMod := strings.ToUpper(strings.TrimSpace(c.Module))
	if len(xlxMod) != 1 || xlxMod[0] < 'A' || xlxMod[0] > 'Z' {
		xlxMod = "D"
	}
	xlxFile := filepath.Join(hostsDataDir(), "XLXHosts.txt")
	dmrNetEnabled := 1
	xlxEnabled := 0
	if isXLX {
		dmrNetEnabled = 0
		xlxEnabled = 1
	}
	dmrPort := c.ServerPort
	if dmrPort <= 0 {
		dmrPort = 62031
	}
	ini := fmt.Sprintf(`[General]
Id=%s
RptAddress=127.0.0.1
RptPort=62032
LocalAddress=127.0.0.1
LocalPort=62031
RFTimeout=10
NetTimeout=10
RuleTrace=0
Daemon=0
Debug=0

[Log]
MQTTLevel=1
DisplayLevel=1

[MQTT]
Host=127.0.0.1
Port=1883
Keepalive=60
Name=dmr-gateway

[Voice]
Enabled=1
Language=%s
Directory=/etc/pu2pny/audio/dmr

[Info]
Callsign=%s
RXFrequency=%d
TXFrequency=%d
Power=1
ColorCode=%d
Duplex=%d
Slot1=%d
Slot2=%d
Latitude=%.4f
Longitude=%.4f
Height=0
Location=%s
Description=PU2PNY-V2
URL=https://pu2pny.local

[XLX Network]
Enabled=%d
Id=%s
File=%s
Port=62030
Password=%s
ReloadTime=60
Slot=%d
TG=6
Base=64000
Startup=%s
Module=%s
Relink=10
UserControl=1
Debug=0

[DMR Network 1]
Enabled=%d
Name=%s
Id=%s
Address=%s
Port=%d
Local=62033
Password=%s
Location=1
Debug=0
PassAllPC=1
PassAllPC=2
PassAllTG=1
PassAllTG=2
`, baseID, voiceLangCode("dmr"), cs, c.RXHz, c.TXHz, ccVal, duplex, slot1, slot2,
		c.Latitude, c.Longitude, nonEmpty(c.Location, "PU2PNY-V2"),
		xlxEnabled, baseID, xlxFile, pw, xlxSlot, xlxStartup, xlxMod,
		dmrNetEnabled, name, netID, nonEmpty(c.ServerAddress, "7242.master.brandmeister.network"), dmrPort, pw)
	return os.WriteFile(filepath.Join(mmdvmDir, "DMRGateway.ini"), []byte(ini), 0o600)
}

func voiceLangCode(mode string) string {
	lang := strings.ToLower(strings.TrimSpace(readFile(setupStatePath("language"))))
	switch mode {
	case "dmr":
		switch lang {
		case "en":
			return "en_GB"
		case "es":
			return "es_ES"
		default:
			return "pt_PT"
		}
	case "dstar":
		switch lang {
		case "es":
			return "espanol"
		case "en":
			return "english_uk"
		default:
			return "portugues"
		}
	default:
		if lang == "es" {
			return "es_ES"
		}
		return "en_GB"
	}
}

func writeYSFGatewayINI(c Config) error {
	_ = writeYSFHostsJSON(&c)
	hostsJSON := filepath.Join(hostsDataDir(), "YSFHosts.json")
	fcsFile := filepath.Join(hostsDataDir(), "FCSHosts.txt")
	startup := canonicalYSFStartup(nonEmpty(c.ServerName, "BR-XLX026"))
	suffix := "ND"
	if strings.EqualFold(c.UseMode, "repeater") {
		suffix = "RPT"
	}
	// XLX reflectors (such as BR-XLX026) require WiresXCommandPassthrough=1 so YSFGateway
	// forwards Wires-X/XLX frames instead of excluding data/control frames locally.
	wiresxPass := 0
	if strings.Contains(strings.ToUpper(startup), "XLX") {
		wiresxPass = 1
	}
	ini := fmt.Sprintf(`[General]
Callsign=%s
Suffix=%s
Id=%s
RptAddress=127.0.0.1
RptPort=3200
LocalAddress=127.0.0.1
LocalPort=4200
WiresXCommandPassthrough=%d
Debug=0
Daemon=0

[Info]
RXFrequency=%d
TXFrequency=%d
Power=1
Latitude=%.4f
Longitude=%.4f
Height=0
Name=%s
Description=PU2PNY-V2

[Log]
MQTTLevel=1
DisplayLevel=1

[APRS]
Enable=0
Description=PU2PNY-V2
Suffix=Y

[MQTT]
Address=127.0.0.1
Port=1883
Keepalive=60
Auth=0
Name=ysf-gateway

[Network]
Startup=%s
InactivityTimeout=10
Reconnect=1
Revert=1
Debug=0

[YSF Network]
Enable=1
Port=42000
Hosts=%s
ReloadTime=60
ParrotAddress=127.0.0.1
ParrotPort=42012
YSF2DMRAddress=127.0.0.1
YSF2DMRPort=42013
YSF2NXDNAddress=127.0.0.1
YSF2NXDNPort=42014
YSF2P25Address=127.0.0.1
YSF2P25Port=42015

[FCS Network]
Enable=1
Rooms=%s
Port=42001

[GPSD]
Enable=0
Address=127.0.0.1
Port=2947

[Remote Commands]
Enable=0
`, c.Callsign, suffix, c.DMRID, wiresxPass, c.RXHz, c.TXHz, c.Latitude, c.Longitude, nonEmpty(c.Location, "PU2PNY-V2"),
		startup, hostsJSON, fcsFile)
	return os.WriteFile(filepath.Join(mmdvmDir, "YSFGateway.ini"), []byte(ini), 0o644)
}

func writeDGIdGatewayINI(c Config) error {
	dgid := c.DGID
	if dgid == 0 {
		if p, ok := c.Profiles["YSF"]; ok && p.DGID > 0 {
			dgid = p.DGID
		}
	}
	ini := fmt.Sprintf(`[General]
Callsign=%s
Id=%s
RptAddress=127.0.0.1
RptPort=3200
LocalAddress=127.0.0.1
LocalPort=4200
RFHangTime=10
NetHangTime=10
Daemon=0

[Log]
MQTTLevel=1
DisplayLevel=1

[MQTT]
Address=127.0.0.1
Port=1883
Keepalive=60
Name=dgid-gateway

[DGId=%d]
Type=YSF
Static=1
Local=42020
Address=%s
Port=%d
`, c.Callsign, c.DMRID, dgid, c.ServerAddress, nonZeroInt(c.ServerPort, 42000))
	return os.WriteFile(filepath.Join(mmdvmDir, "DGIdGateway.ini"), []byte(ini), 0o644)
}

func writeDStarGatewayCFG(c Config) error {
	syncDStarAudioIntoHosts()
	localMod := nonEmpty(c.DStarLocalMod, "B")
	remoteMod := nonEmpty(c.Module, "D")
	freqMHz := float64(c.RXHz) / 1e6
	offMHz := float64(c.TXHz-c.RXHz) / 1e6
	baseRef := nonEmpty(c.ServerName, "XLX026")
	ref := baseRef
	if !strings.Contains(ref, " ") && len(remoteMod) == 1 {
		ref = baseRef + " " + remoteMod
	}
	cfg := fmt.Sprintf(`[Gateway]
type=hotspot
callsign=%s
address=0.0.0.0
hbAddress=127.0.0.1
hbPort=20010
latitude=%.4f
longitude=%.4f
description1=PU2PNY-V2
description2=Buildroot Universal
url=https://pu2pny.local
language=%s

[ircddb_1]
enabled=true
hostname=ircv4.openquad.net
username=%s
password=

[Repeater_1]
enabled=true
band=%s
callsign=%s
address=127.0.0.1
port=20011
type=hb
reflector=%s
reflectorAtStartup=true
reflectorReconnect=30
frequency=%.6f
offset=%.6f
rangeKm=10

[DExtra]
enabled=true
maxDongles=2

[DPlus]
enabled=true
maxDongles=2
login=%s

[DCS]
enabled=true

[Paths]
data=%s/
log=/var/log/dstargateway/
`, c.Callsign, c.Latitude, c.Longitude, voiceLangCode("dstar"), c.Callsign, localMod, c.Callsign, ref, freqMHz, offMHz, c.Callsign, hostsDataDir())
	return os.WriteFile(filepath.Join(mmdvmDir, "dstargateway.cfg"), []byte(cfg), 0o644)
}

func writeP25GatewayINI(c Config) error {
	hostsFile := filepath.Join(hostsDataDir(), "P25Hosts.txt")
	startup := nonEmpty(c.ServerName, "10200")
	if m := digitsRx.FindString(startup); m != "" {
		startup = m
	}
	ini := fmt.Sprintf(`[General]
Callsign=%s
RptAddress=127.0.0.1
RptPort=32010
LocalPort=42020
Daemon=0

[Voice]
Enabled=1
Language=%s
Directory=/etc/pu2pny/audio/p25
AnnounceStatic=1

[Log]
MQTTLevel=1
DisplayLevel=1

[MQTT]
Host=127.0.0.1
Port=1883
Keepalive=60
Name=p25-gateway

[Network]
Port=42010
HostsFile1=%s
ReloadTime=60
Startup=%s
InactivityTimeout=0
Revert=0
Debug=0
`, c.Callsign, voiceLangCode("p25"), hostsFile, startup)
	return os.WriteFile(filepath.Join(mmdvmDir, "P25Gateway.ini"), []byte(ini), 0o644)
}

func writeNXDNGatewayINI(c Config) error {
	hostsFile := filepath.Join(hostsDataDir(), "NXDNHosts.txt")
	startup := nonEmpty(c.ServerName, "65000")
	if m := digitsRx.FindString(startup); m != "" {
		startup = m
	}
	ini := fmt.Sprintf(`[General]
Callsign=%s
RptProtocol=Icom
RptAddress=127.0.0.1
RptPort=14021
LocalPort=14020
Daemon=0

[Voice]
Enabled=1
Language=%s
Directory=/etc/pu2pny/audio/nxdn
AnnounceStatic=1

[Log]
MQTTLevel=1
DisplayLevel=1

[MQTT]
Host=127.0.0.1
Port=1883
Keepalive=60
Name=nxdn-gateway

[Network]
Port=14050
HostsFile1=%s
ReloadTime=60
Startup=%s
InactivityTimeout=0
Revert=0
Debug=0
`, c.Callsign, voiceLangCode("nxdn"), hostsFile, startup)
	return os.WriteFile(filepath.Join(mmdvmDir, "NXDNGateway.ini"), []byte(ini), 0o644)
}

func writeDAPNETGatewayINI(c Config) error {
	ini := fmt.Sprintf(`[General]
Callsign=%s
RptAddress=127.0.0.1
RptPort=3800
LocalAddress=127.0.0.1
LocalPort=4800
Daemon=0

[Log]
MQTTLevel=1
DisplayLevel=1

[MQTT]
Host=127.0.0.1
Port=1883
Keepalive=60
Name=dapnet-gateway

[DAPNET]
Address=%s
Port=%d
AuthKey=%s
SendTime=1
Debug=0
`, c.Callsign, nonEmpty(c.ServerAddress, "dapnet.afu.rwth-aachen.de"), nonZeroInt(c.ServerPort, 43434), c.ServerPassword)
	return os.WriteFile(filepath.Join(mmdvmDir, "DAPNETGateway.ini"), []byte(ini), 0o600)
}

func writeM17GatewayINI(c Config) error {
	hostsFile := filepath.Join(hostsDataDir(), "M17Hosts.txt")
	baseRef := nonEmpty(c.ServerName, "M17-M17")
	mod := nonEmpty(c.Module, "C")
	startup := baseRef
	if !strings.Contains(startup, " ") && len(mod) == 1 {
		startup = baseRef + " " + mod
	}
	ini := fmt.Sprintf(`[General]
Callsign=%s
Suffix=M
RptAddress=127.0.0.1
RptPort=17011
LocalAddress=127.0.0.1
LocalPort=17010
Daemon=0

[Voice]
Enabled=1
Language=%s
Directory=/etc/pu2pny/audio/m17

[Network]
Port=17000
HostsFile1=%s
ReloadTime=60
Startup=%s
Revert=0
Debug=0
`, c.Callsign, voiceLangCode("m17"), hostsFile, startup)
	return os.WriteFile(filepath.Join(mmdvmDir, "M17Gateway.ini"), []byte(ini), 0o644)
}

func writeFMGatewayINI(c Config) error {
	ini := fmt.Sprintf(`[General]
Callsign=%s
RptAddress=127.0.0.1
RptPort=3810
LocalAddress=127.0.0.1
LocalPort=4810
Daemon=0

[Log]
MQTTLevel=1
DisplayLevel=1

[MQTT]
Host=127.0.0.1
Port=1883
Keepalive=60
Name=fm-gateway

[Network]
Type=USRP
Address=%s
Port=%d
LocalPort=4811
Debug=0
`, c.Callsign, nonEmpty(c.ServerAddress, "127.0.0.1"), nonZeroInt(c.ServerPort, 34001))
	return os.WriteFile(filepath.Join(mmdvmDir, "FMGateway.ini"), []byte(ini), 0o644)
}

func nonEmpty(v, def string) string {
	if strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

func nonZeroInt(v, def int) int {
	if v > 0 {
		return v
	}
	return def
}

// ---- HTTP handlers ---------------------------------------------------------

func configHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, 200, configAsMap())
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "GET or POST", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	var in struct {
		Action      string `json:"action"`
		Public      *bool  `json:"public"`
		RXOffset    *int   `json:"rx_offset"`
		TXOffset    *int   `json:"tx_offset"`
		RFLevel     *int   `json:"rf_level"`
		RXLevel     *int   `json:"rx_level"`
		TXLevel     *int   `json:"tx_level"`
		TalkerAlias *bool  `json:"talker_alias"`
		ModemPort   string `json:"modem_port"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "payload inválido"})
		return
	}
	c := loadConfig()
	if in.Public != nil {
		c.Public = *in.Public
	}
	if in.RXOffset != nil {
		c.RXOffset = *in.RXOffset
	}
	if in.TXOffset != nil {
		c.TXOffset = *in.TXOffset
	}
	if in.RFLevel != nil && *in.RFLevel >= 1 && *in.RFLevel <= 100 {
		c.RFLevel = *in.RFLevel
	}
	if in.RXLevel != nil && *in.RXLevel >= 1 && *in.RXLevel <= 100 {
		c.RXLevel = *in.RXLevel
	}
	if in.TXLevel != nil && *in.TXLevel >= 1 && *in.TXLevel <= 100 {
		c.TXLevel = *in.TXLevel
	}
	if in.TalkerAlias != nil {
		c.TalkerAlias = *in.TalkerAlias
	}
	if strings.TrimSpace(in.ModemPort) != "" {
		c.ModemPort = strings.TrimSpace(in.ModemPort)
	}
	if err := saveConfig(c); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao salvar configuração"})
		return
	}
	go restartRadio()
	writeJSON(w, 200, map[string]any{"ok": true, "config": configAsMap()})
}

func identityHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	var in struct {
		Callsign string `json:"callsign"`
		DMRID    string `json:"dmr_id"`
		Name     string `json:"name"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "pedido inválido"})
		return
	}
	in.Callsign = strings.ToUpper(strings.TrimSpace(in.Callsign))
	in.DMRID = strings.TrimSpace(in.DMRID)
	if !callsignRx.MatchString(in.Callsign) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "indicativo inválido"})
		return
	}
	if !dmrRx.MatchString(in.DMRID) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "DMR ID inválido (4 a 9 dígitos)"})
		return
	}
	c := loadConfig()
	c.Callsign, c.DMRID = in.Callsign, in.DMRID
	if strings.TrimSpace(in.Name) != "" {
		c.OperatorName = strings.TrimSpace(in.Name)
	}
	if err := saveConfig(c); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao salvar identidade"})
		return
	}
	go restartRadio()
	writeJSON(w, 200, map[string]any{"ok": true, "message": "Identidade salva e MMDVMHost reiniciando."})
}

func parseFreqHz(hz int64, mhzStr string) int64 {
	if hz > 0 {
		return hz
	}
	s := strings.TrimSpace(strings.ReplaceAll(mhzStr, ",", "."))
	if s == "" {
		return 0
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v <= 0 {
		return 0
	}
	if v > 1000000 {
		return int64(v + 0.5)
	}
	return int64(v*1000000.0 + 0.5)
}

func sanitizeProfile(p ProtocolProfile) map[string]any {
	return map[string]any{
		"protocol":           p.Protocol,
		"rx_hz":              p.RXHz,
		"tx_hz":              p.TXHz,
		"use_mode":           nonEmpty(p.UseMode, "hotspot"),
		"server_name":        p.ServerName,
		"server_address":     p.ServerAddress,
		"server_port":        p.ServerPort,
		"password_set":       p.ServerPassword != "",
		"network_kind":       p.NetworkKind,
		"module":             p.Module,
		"dstar_local_module": nonEmpty(p.DStarLocalMod, "B"),
		"color_code":         p.ColorCode,
		"dmr_slot":           nonEmpty(p.DMRSlot, "2"),
		"essid":              p.ESSID,
		"dgid":               p.DGID,
		"nac":                nonZeroInt(p.NAC, 293),
		"ran":                nonZeroInt(p.RAN, 1),
		"talker_alias":       p.TalkerAlias,
	}
}

func protocolProfilesHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		c := loadConfig()
		profiles := map[string]any{}
		for k, p := range c.Profiles {
			profiles[k] = sanitizeProfile(p)
		}
		if c.Protocol != "" && c.RXHz > 0 {
			if _, exists := profiles[c.Protocol]; !exists {
				profiles[c.Protocol] = sanitizeProfile(ProtocolProfile{
					Protocol: c.Protocol, RXHz: c.RXHz, TXHz: c.TXHz, UseMode: c.UseMode,
					ServerName: c.ServerName, ServerAddress: c.ServerAddress, ServerPort: c.ServerPort,
					ServerPassword: c.ServerPassword, NetworkKind: c.NetworkKind, Module: c.Module,
					DStarLocalMod: c.DStarLocalMod, ColorCode: c.ColorCode, DMRSlot: c.DMRSlot,
					ESSID: c.ESSID, DGID: c.DGID, NAC: c.NAC, RAN: c.RAN, TalkerAlias: c.TalkerAlias,
				})
			}
		}
		writeJSON(w, 200, map[string]any{
			"active_protocol": c.Protocol,
			"profiles":        profiles,
			"supported":       []string{"DMR", "DSTAR", "YSF", "P25", "NXDN", "POCSAG", "M17", "FM"},
		})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "GET or POST", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	var in struct {
		Action         string `json:"action"`
		Protocol       string `json:"protocol"`
		Callsign       string `json:"callsign"`
		DMRID          string `json:"dmr_id"`
		RXHz           int64  `json:"rx_hz"`
		TXHz           int64  `json:"tx_hz"`
		RXMHz          string `json:"rx"`
		TXMHz          string `json:"tx"`
		UseMode        string `json:"use_mode"`
		ServerName     string `json:"server_name"`
		ServerAddress  string `json:"server_address"`
		ServerPort     int    `json:"server_port"`
		ServerPassword string `json:"server_password"`
		Password       string `json:"password"`
		NetworkKind    string `json:"network_kind"`
		Module         string `json:"module"`
		DStarLocalMod  string `json:"dstar_local_module"`
		ColorCode      int    `json:"color_code"`
		DMRSlot        string `json:"dmr_slot"`
		ESSID          string `json:"essid"`
		DGID           int    `json:"dgid"`
		NAC            int    `json:"nac"`
		RAN            int    `json:"ran"`
		RXOffset       *int   `json:"rx_offset"`
		TXOffset       *int   `json:"tx_offset"`
		RFLevel        *int   `json:"rf_level"`
		DMRJitter      *int   `json:"dmr_jitter"`
		Public         *bool  `json:"public"`
		TalkerAlias    *bool  `json:"talker_alias"`
		Activate       *bool  `json:"activate"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&in) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "pedido inválido"})
		return
	}
	proto := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(in.Protocol), "-", ""))
	if !supportedProtocols[proto] {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "protocolo não suportado (use DMR, DSTAR, YSF, P25, NXDN, POCSAG, M17 ou FM)"})
		return
	}

	c := loadConfig()
	if in.Action == "activate" {
		if p, ok := c.Profiles[proto]; ok {
			applyProfileToConfig(&c, p)
		} else if c.Protocol != proto || c.RXHz == 0 {
			writeJSON(w, 409, map[string]any{"ok": false, "error": "salve primeiro o perfil para " + proto})
			return
		}
		if err := saveConfig(c); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao ativar perfil"})
			return
		}
		go restartRadio()
		writeJSON(w, 200, map[string]any{"ok": true, "message": "Protocolo " + proto + " ativado com MMDVM-Host + gateway."})
		return
	}

	if in.Action != "" && in.Action != "save" && in.Action != "apply" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "ação inválida"})
		return
	}
	// Accept optional inline identity so the user can configure identity + protocol seamlessly
	if cs := strings.ToUpper(strings.TrimSpace(in.Callsign)); cs != "" {
		if !callsignRx.MatchString(cs) {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "indicativo inválido"})
			return
		}
		c.Callsign = cs
	}
	if id := strings.TrimSpace(in.DMRID); id != "" {
		if !dmrRx.MatchString(id) {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "DMR ID inválido (4 a 9 dígitos)"})
			return
		}
		c.DMRID = id
	}
	if c.Callsign == "" {
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": "salve seu indicativo antes de configurar o protocolo"})
		return
	}
	if proto == "DMR" && c.DMRID == "" {
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": "salve o DMR ID antes de configurar DMR"})
		return
	}

	rxHz := parseFreqHz(in.RXHz, in.RXMHz)
	txHz := parseFreqHz(in.TXHz, in.TXMHz)
	if rxHz == 0 {
		if prev, ok := c.Profiles[proto]; ok && prev.RXHz > 0 {
			rxHz = prev.RXHz
			if txHz == 0 {
				txHz = prev.TXHz
			}
		} else if c.RXHz > 0 {
			rxHz = c.RXHz
			if txHz == 0 {
				txHz = c.TXHz
			}
		}
	}
	if rxHz < 1000000 || rxHz > 1300000000 {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "frequência RX inválida; informe em MHz (ex.: 438.800) ou Hz"})
		return
	}
	mode := strings.ToLower(strings.TrimSpace(in.UseMode))
	if mode == "" {
		mode = nonEmpty(c.UseMode, "hotspot")
	}
	if mode != "hotspot" && mode != "repeater" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "modo deve ser hotspot ou repeater"})
		return
	}
	if mode == "hotspot" {
		txHz = rxHz
	} else if txHz < 1000000 || txHz > 1300000000 {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "frequência TX inválida para modo repetidora"})
		return
	}
	in.ServerAddress = strings.TrimSpace(in.ServerAddress)
	if in.ServerAddress == "" && proto != "FM" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "informe o servidor ou refletor"})
		return
	}
	if proto != "DSTAR" && (in.ServerPort < 1 || in.ServerPort > 65535) {
		if proto == "FM" && in.ServerPort == 0 {
			in.ServerPort = 34001
			if in.ServerAddress == "" {
				in.ServerAddress = "127.0.0.1"
			}
		} else {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "informe uma porta válida (1 a 65535)"})
			return
		}
	}
	if in.ServerName == "" {
		in.ServerName = in.ServerAddress
	}
	if in.NetworkKind == "" {
		in.NetworkKind = proto
	}
	in.Module = strings.ToUpper(strings.TrimSpace(in.Module))
	if in.Module != "" && (len(in.Module) != 1 || in.Module[0] < 'A' || in.Module[0] > 'Z') {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "módulo remoto deve ser uma letra de A a Z"})
		return
	}
	localMod := strings.ToUpper(strings.TrimSpace(in.DStarLocalMod))
	if localMod != "" && localMod != "A" && localMod != "B" && localMod != "C" && localMod != "D" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "módulo local D-Star deve ser A, B, C ou D"})
		return
	}
	if localMod == "" {
		localMod = nonEmpty(c.DStarLocalMod, "B")
	}
	if proto == "DMR" {
		if in.ColorCode < 0 || in.ColorCode > 15 {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "Color Code deve ser de 0 a 15"})
			return
		}
		if in.DMRSlot == "" {
			in.DMRSlot = "2"
		}
		if in.DMRSlot != "1" && in.DMRSlot != "2" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "slot DMR deve ser 1 ou 2"})
			return
		}
	}
	pass := in.ServerPassword
	if pass == "" {
		pass = in.Password
	}
	if pass == "" {
		if prev, ok := c.Profiles[proto]; ok {
			pass = prev.ServerPassword
		} else if c.Protocol == proto {
			pass = c.ServerPassword
		}
	}
	ta := c.TalkerAlias
	if in.TalkerAlias != nil {
		ta = *in.TalkerAlias
	}
	if in.Public != nil {
		c.Public = *in.Public
	}
	if in.RXOffset != nil && *in.RXOffset >= -10000 && *in.RXOffset <= 10000 {
		c.RXOffset = *in.RXOffset
	}
	if in.TXOffset != nil && *in.TXOffset >= -10000 && *in.TXOffset <= 10000 {
		c.TXOffset = *in.TXOffset
	}
	if in.RFLevel != nil && *in.RFLevel >= 1 && *in.RFLevel <= 100 {
		c.RFLevel = *in.RFLevel
	}
	if in.DMRJitter != nil && *in.DMRJitter >= 180 && *in.DMRJitter <= 600 {
		c.DMRJitter = *in.DMRJitter
	}
	prof := ProtocolProfile{
		Protocol: proto, RXHz: rxHz, TXHz: txHz, UseMode: mode,
		ServerName: in.ServerName, ServerAddress: in.ServerAddress, ServerPort: in.ServerPort,
		ServerPassword: pass, NetworkKind: in.NetworkKind, Module: in.Module,
		DStarLocalMod: localMod, ColorCode: in.ColorCode, DMRSlot: in.DMRSlot,
		ESSID: strings.TrimSpace(in.ESSID), DGID: in.DGID,
		NAC: nonZeroInt(in.NAC, 293), RAN: nonZeroInt(in.RAN, 1), TalkerAlias: ta,
	}
	c.Profiles[proto] = prof

	shouldActivate := true
	if in.Activate != nil {
		shouldActivate = *in.Activate
	}
	if shouldActivate || c.Protocol == "" || c.Protocol == proto {
		applyProfileToConfig(&c, prof)
	}
	if err := saveConfig(c); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao salvar perfil"})
		return
	}
	// Mark initial setup complete once a protocol is configured
	if !setupIsComplete() {
		_ = writeSetupState("setup-complete", []byte("complete\n"))
	}
	if shouldActivate {
		go restartRadio()
		writeJSON(w, 200, map[string]any{
			"ok":      true,
			"changed": true,
			"active":  true,
			"message": "Perfil " + proto + " salvo e ativado! MMDVM-Host + gateway reiniciando.",
		})
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"changed": false,
		"active":  false,
		"message": "Perfil " + proto + " salvo sem reiniciar o protocolo ativo.",
	})
}

func applyProfileToConfig(c *Config, p ProtocolProfile) {
	c.Protocol = p.Protocol
	c.RXHz = p.RXHz
	c.TXHz = p.TXHz
	c.UseMode = p.UseMode
	c.ServerName = p.ServerName
	c.ServerAddress = p.ServerAddress
	c.ServerPort = p.ServerPort
	if p.ServerPassword != "" {
		c.ServerPassword = p.ServerPassword
	}
	c.NetworkKind = p.NetworkKind
	c.Module = p.Module
	if p.DStarLocalMod != "" {
		c.DStarLocalMod = p.DStarLocalMod
	}
	c.ColorCode = p.ColorCode
	if p.DMRSlot != "" {
		c.DMRSlot = p.DMRSlot
	}
	c.ESSID = p.ESSID
	c.DGID = p.DGID
	if p.NAC > 0 {
		c.NAC = p.NAC
	}
	if p.RAN > 0 {
		c.RAN = p.RAN
	}
	c.TalkerAlias = p.TalkerAlias
}

func protocolApplyHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 16384))
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "pedido inválido"})
		return
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "JSON inválido"})
		return
	}
	if _, ok := m["action"]; !ok {
		m["action"] = "apply"
	}
	m["activate"] = true
	encoded, _ := json.Marshal(m)
	r.Body = io.NopCloser(bytes.NewReader(encoded))
	protocolProfilesHandler(w, r)
}

// ---- Expert Config Export / Import (delegates to 2pny-config-tool) --------

func configExportHandler(w http.ResponseWriter, r *http.Request) {
	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("pu2pny-export-%d.tar.gz", time.Now().UnixNano()))
	defer os.Remove(tmp)
	out, err := run(20*time.Second, "/usr/bin/python3", "/usr/local/sbin/2pny-config-tool", "export", tmp)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao exportar backup", "detail": strings.TrimSpace(out)})
		return
	}
	data, err := os.ReadFile(tmp)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao ler arquivo exportado"})
		return
	}
	fname := fmt.Sprintf("pu2pny-backup-%s.tar.gz", time.Now().UTC().Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+fname+"\"")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func configImportHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "arquivo multipart inválido"})
		return
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "envie o arquivo no campo 'file'"})
		return
	}
	defer f.Close()
	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("pu2pny-import-%d.tar.gz", time.Now().UnixNano()))
	defer os.Remove(tmp)
	blob, err := io.ReadAll(io.LimitReader(f, 16<<20))
	if err != nil || os.WriteFile(tmp, blob, 0o600) != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao gravar arquivo temporário"})
		return
	}
	out, err := run(25*time.Second, "/usr/bin/python3", "/usr/local/sbin/2pny-config-tool", "import", tmp)
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "falha ao importar backup", "detail": strings.TrimSpace(out)})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "reboot_required": true, "message": "Configuração importada com sucesso."})
}
