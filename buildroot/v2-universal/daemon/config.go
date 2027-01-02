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
	DMRSlot1TGs    string `json:"dmr_slot1_tgs,omitempty"`
	DMRSlot2TGs    string `json:"dmr_slot2_tgs,omitempty"`
	DMRNet2Enabled bool   `json:"dmr_net2_enabled,omitempty"`
	DMRNet2Name    string `json:"dmr_net2_name,omitempty"`
	DMRNet2Address string `json:"dmr_net2_address,omitempty"`
	DMRNet2Port    int    `json:"dmr_net2_port,omitempty"`
	DMRNet2Pass    string `json:"dmr_net2_password,omitempty"`
	DMRNet2Kind    string `json:"dmr_net2_kind,omitempty"`
	DMRNet2Module  string `json:"dmr_net2_module,omitempty"`
	DMRNet2ESSID   string `json:"dmr_net2_essid,omitempty"`
	ESSID          string `json:"essid,omitempty"`
	DGID           int    `json:"dgid,omitempty"`
	NAC            int    `json:"nac,omitempty"`
	RAN            int    `json:"ran,omitempty"`
	TalkerAlias    bool   `json:"talker_alias"`
	Manual         bool   `json:"manual,omitempty"` // the server was typed, not chosen in the list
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
	DMRSlot1TGs    string                     `json:"dmr_slot1_tgs,omitempty"`
	DMRSlot2TGs    string                     `json:"dmr_slot2_tgs,omitempty"`
	DMRNet2Enabled bool                       `json:"dmr_net2_enabled,omitempty"`
	DMRNet2Name    string                     `json:"dmr_net2_name,omitempty"`
	DMRNet2Address string                     `json:"dmr_net2_address,omitempty"`
	DMRNet2Port    int                        `json:"dmr_net2_port,omitempty"`
	DMRNet2Pass    string                     `json:"dmr_net2_password,omitempty"`
	DMRNet2Kind    string                     `json:"dmr_net2_kind,omitempty"`
	DMRNet2Module  string                     `json:"dmr_net2_module,omitempty"`
	DMRNet2ESSID   string                     `json:"dmr_net2_essid,omitempty"`
	ESSID          string                     `json:"essid,omitempty"`
	DGID           int                        `json:"dgid,omitempty"`
	NAC            int                        `json:"nac,omitempty"`
	RAN            int                        `json:"ran,omitempty"`
	NXDNID         int                        `json:"nxdn_id,omitempty"` // owner, for private access in NXDN
	RXHz           int64                      `json:"rx_hz"`
	TXHz           int64                      `json:"tx_hz"`
	UseMode        string                     `json:"use_mode"`
	Public         bool                       `json:"public"` // false => SelfOnly=1 (private)
	SemiPublic     bool                       `json:"semi_public,omitempty"`
	AllowedCalls   []string                   `json:"allowed_calls,omitempty"`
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
	Manual         bool                       `json:"manual,omitempty"`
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
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomicSync(configPath(), b, 0o600); err != nil {
		return err
	}
	return writeAllRadioConfigs(c)
}

func configAsMap() map[string]any {
	c := loadConfig()
	return map[string]any{
		"callsign":            c.Callsign,
		"operator_name":       c.OperatorName,
		"dmr_id":              c.DMRID,
		"protocol":            c.Protocol,
		"server_name":         c.ServerName,
		"server_address":      c.ServerAddress,
		"server_port":         c.ServerPort,
		"password_set":        c.ServerPassword != "",
		"network_kind":        c.NetworkKind,
		"module":              c.Module,
		"dstar_local_module":  nonEmpty(c.DStarLocalMod, "B"),
		"color_code":          c.ColorCode,
		"dmr_slot":            c.DMRSlot,
		"dmr_slot1_tgs":       c.DMRSlot1TGs,
		"dmr_slot2_tgs":       c.DMRSlot2TGs,
		"dmr_net2_enabled":    c.DMRNet2Enabled,
		"dmr_net2_name":       c.DMRNet2Name,
		"dmr_net2_address":    c.DMRNet2Address,
		"dmr_net2_port":       c.DMRNet2Port,
		"dmr_net2_pass_set":   c.DMRNet2Pass != "",
		"dmr_net2_kind":       c.DMRNet2Kind,
		"dmr_net2_module":     c.DMRNet2Module,
		"dmr_net2_essid":      c.DMRNet2ESSID,
		"essid":               c.ESSID,
		"dgid":                c.DGID,
		"nac":                 nonZeroInt(c.NAC, 293),
		"ran":                 nonZeroInt(c.RAN, 1),
		"nxdn_id":             c.NXDNID,
		"rx_hz":               c.RXHz,
		"tx_hz":               c.TXHz,
		"use_mode":            c.UseMode,
		"public":              c.Public,
		"access":              accessMode(c),
		"satellite_refused":   boardRefusesSatellite(c),
		"allowed_calls":       strings.Join(c.AllowedCalls, " "),
		"rx_offset":           c.RXOffset,
		"tx_offset":           c.TXOffset,
		"rf_level":            c.RFLevel,
		"rx_level":            c.RXLevel,
		"tx_level":            c.TXLevel,
		"dmr_jitter":          c.DMRJitter,
		"modem_port":          effectiveModemPort(c),
		"talker_alias":        c.TalkerAlias,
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

func parseTGList(raw string) []int {
	sep := func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
	}
	seen := map[int]bool{}
	var out []int
	for _, tok := range strings.FieldsFunc(raw, sep) {
		n, err := strconv.Atoi(strings.TrimSpace(tok))
		if err != nil || n <= 0 || n > 16777215 || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	return out
}

func joinTGList(tgs []int) string {
	parts := make([]string, len(tgs))
	for i, n := range tgs {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ",")
}

func effectiveDuplex(c Config) bool {
	if !strings.EqualFold(c.UseMode, "repeater") {
		return false
	}
	if c.RXHz <= 0 || c.TXHz <= 0 || c.RXHz == c.TXHz {
		return false
	}
	variant, _, _ := detectedModemVariant()
	return variant != "simplex"
}

func dmrSupportsRPTOOptions(kind string) bool {
	switch strings.ToUpper(strings.TrimSpace(kind)) {
	case "FREEDMR", "DMR+", "HBLINK", "DMR":
		return true
	default:
		return false
	}
}

func buildDMROptions(kind string, slot1TGs, slot2TGs []int) string {
	if !dmrSupportsRPTOOptions(kind) {
		return ""
	}
	var parts []string
	for i, tg := range slot1TGs {
		if i >= 5 {
			break
		}
		parts = append(parts, fmt.Sprintf("TS1_%d=%d", i+1, tg))
	}
	for i, tg := range slot2TGs {
		if i >= 5 {
			break
		}
		parts = append(parts, fmt.Sprintf("TS2_%d=%d", i+1, tg))
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, ";") + ";"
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
	duplex := boolInt(effectiveDuplex(c))
	selfOnly := boolInt(!c.Public)
	dmrSelfOnly, dmrList := dmrAccess(c)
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
	// Upstream g4klx/MMDVM-Host DMRNetwork.cpp drops slotNo == 1 in DMO (Duplex=0),
	// so Simplex MUST always keep Slot1=0, Slot2=1 on the local host<->gateway link.
	slot1, slot2 := 0, 1
	if duplex == 1 {
		switch c.DMRSlot {
		case "1":
			slot1, slot2 = 1, 0
		case "both":
			slot1, slot2 = 1, 1
		default:
			slot1, slot2 = 0, 1
		}
	}
	tgs1 := parseTGList(c.DMRSlot1TGs)
	tgs2 := parseTGList(c.DMRSlot2TGs)
	dmrTGWhitelist := ""
	if duplex == 1 {
		if len(tgs1) > 0 {
			dmrTGWhitelist += "Slot1TGWhiteList=" + joinTGList(tgs1) + "\n"
		}
		if len(tgs2) > 0 {
			dmrTGWhitelist += "Slot2TGWhiteList=" + joinTGList(tgs2) + "\n"
		}
	} else if !c.DMRNet2Enabled {
		var simpTGs []int
		if c.DMRSlot == "1" {
			simpTGs = tgs1
		} else if c.DMRSlot == "both" {
			seen := map[int]bool{}
			for _, tg := range append(append([]int{}, tgs1...), tgs2...) {
				if !seen[tg] {
					seen[tg] = true
					simpTGs = append(simpTGs, tg)
				}
			}
		} else {
			simpTGs = tgs2
		}
		if len(simpTGs) > 0 {
			dmrTGWhitelist += "Slot2TGWhiteList=" + joinTGList(simpTGs) + "\n"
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
Enable=%d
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
%sTrace=0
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
%sAckReply=1
AckTime=750
ErrorReply=1
RemoteGateway=0

[DMR]
Enable=%d
Beacons=0
ColorCode=%d
SelfOnly=%d
%sEmbeddedLCOnly=0
DumpTAData=%d
CallHang=3
TXHang=4
Protect=0
%s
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
%sRAN=%d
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
		boolInt(!loadVoiceSettings().MorseOff), cs,
		port, modemBaud, rxHz, txHz,
		c.TXInvert, c.RXInvert, c.PTTInvert,
		c.RXOffset, c.TXOffset,
		c.RXLevel, c.TXLevel, c.RFLevel, rssiMappingLine(),
		boolInt(nextionNeedsTransparentData(loadDisplayConfig())),
		protoOn(c.Protocol, "DSTAR"), mod, selfOnly, dstarWhiteList(c),
		protoOn(c.Protocol, "DMR"), ccVal, dmrSelfOnly, dmrList, boolInt(c.TalkerAlias),
		dmrTGWhitelist,
		protoOn(c.Protocol, "YSF"), selfOnly,
		protoOn(c.Protocol, "P25"), nacVal, selfOnly,
		protoOn(c.Protocol, "NXDN"), nxdnIDLine(c), ranVal, selfOnly,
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

// aside counts the short jobs that go on after the answer, so that the tests can wait.
var aside sync.WaitGroup

func goAside(f func()) {
	aside.Add(1)
	go func() { defer aside.Done(); f() }()
}

func writeAllRadioConfigs(c Config) error {
	ensureHostsSeeded()
	migrateLegacyIDList()
	// 300 thousand lines take several seconds on a Pi Zero. Once a usable list exists,
	// refresh it aside instead of keeping the panel waiting.
	if st, err := os.Stat(displayIDsPath()); err == nil && st.Size() > 0 {
		goAside(func() { _, _ = buildDisplayIDs(c) })
	} else {
		_, _ = buildDisplayIDs(c)
	}
	if err := os.MkdirAll(mmdvmDir, 0o755); err != nil {
		return err
	}
	if err := writeFileAtomicSync(filepath.Join(mmdvmDir, "MMDVM-Host.ini"), []byte(renderMMDVMHostINI(c)), 0o644); err != nil {
		return err
	}
	cleanFlagFiles()
	// Always keep display configs synced regardless of protocol state
	defer func() {
		_ = writeDisplayConfigsWithConfig(loadDisplayConfig(), c)
		feedScreen(c, false)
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

func xlxStartupFromName(name string) string {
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
	return xlxStartup
}

func formatDMRNetworkSection(index int, name, netID, addr string, port, localPort int, pw, kind string, rules []string, opts string) string {
	loc := 0
	if strings.EqualFold(kind, "BrandMeister") {
		loc = 1
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n[DMR Network %d]\n", index)
	fmt.Fprintf(&b, "Enabled=1\n")
	fmt.Fprintf(&b, "Name=%s\n", nonEmpty(name, fmt.Sprintf("DMR_Network_%d", index)))
	fmt.Fprintf(&b, "Id=%s\n", netID)
	fmt.Fprintf(&b, "Address=%s\n", addr)
	fmt.Fprintf(&b, "Port=%d\n", port)
	fmt.Fprintf(&b, "Local=%d\n", localPort)
	fmt.Fprintf(&b, "Password=%s\n", iniPassword(pw))
	if opts != "" {
		fmt.Fprintf(&b, "Options=%s\n", opts)
	}
	fmt.Fprintf(&b, "Location=%d\n", loc)
	fmt.Fprintf(&b, "Debug=0\n")
	for _, r := range rules {
		fmt.Fprintf(&b, "%s\n", r)
	}
	return b.String()
}

func dmrNetRulesForSlot(kind string, rfSlot int, duplex bool) []string {
	isTGIF := strings.EqualFold(kind, "TGIF")
	if rfSlot == 1 {
		if isTGIF {
			return []string{"TGRewrite0=1,1,2,1,9999998", "SrcRewrite0=2,1,1,1,9999998"}
		}
		if !duplex {
			// Simplex local RF is always Slot 2; bridge bidirectionally to Network Slot 1.
			return []string{"TGRewrite0=2,1,1,1,9999998", "PCRewrite0=2,1,1,1,16777214", "SrcRewrite0=1,1,2,1,9999998"}
		}
		return []string{"PassAllPC=1", "PassAllTG=1"}
	}
	return []string{"PassAllPC=2", "PassAllTG=2"}
}

func writeDMRGatewayINI(c Config) error {
	baseID := strings.TrimSpace(c.DMRID)
	if baseID == "" {
		baseID = "0000000"
	}
	pw := c.ServerPassword
	if pw == "" {
		pw = dmrFallbackPassword(c.NetworkKind)
	}
	name := nonEmpty(c.ServerName, "DMR_Network_1")
	cs := nonEmpty(c.Callsign, "N0CALL")
	isDuplex := effectiveDuplex(c)
	duplex := boolInt(isDuplex)
	slot1, slot2 := 0, 1
	if isDuplex {
		switch c.DMRSlot {
		case "1":
			slot1, slot2 = 1, 0
		case "both":
			slot1, slot2 = 1, 1
		default:
			slot1, slot2 = 0, 1
		}
	}
	ccVal := c.ColorCode
	if ccVal < 0 || ccVal > 15 {
		ccVal = 1
	}
	tgs1 := parseTGList(c.DMRSlot1TGs)
	tgs2 := parseTGList(c.DMRSlot2TGs)

	isXLX1 := strings.EqualFold(c.NetworkKind, "XLX") || strings.HasPrefix(strings.ToUpper(strings.TrimSpace(c.ServerName)), "XLX")
	dual := c.DMRSlot == "both" && c.DMRNet2Enabled && strings.TrimSpace(c.DMRNet2Address) != ""
	isXLX2 := dual && (strings.EqualFold(c.DMRNet2Kind, "XLX") || strings.HasPrefix(strings.ToUpper(strings.TrimSpace(c.DMRNet2Name)), "XLX"))

	xlxEnabled := 0
	xlxSlot := 2
	xlxFile, xlxStartup := xlxHosts(c.Manual, name, c.ServerAddress)
	xlxMod := strings.ToUpper(strings.TrimSpace(c.Module))
	xlxPW := pw
	if len(xlxMod) != 1 || xlxMod[0] < 'A' || xlxMod[0] > 'Z' {
		xlxMod = "D"
	}

	xlxPort := 62030
	if c.Manual && isXLX1 && c.ServerPort > 0 {
		xlxPort = c.ServerPort
	}

	net1ID := baseID
	net2ID := baseID
	if len(baseID) == 7 {
		if !isXLX1 && len(c.ESSID) == 2 {
			net1ID = baseID + c.ESSID
		}
		if dual && !isXLX2 {
			if len(c.DMRNet2ESSID) == 2 {
				net2ID = baseID + c.DMRNet2ESSID
			}
			// Avoid identical login ID collisions when connecting two non-XLX DMR networks
			if !isXLX1 && net1ID == net2ID {
				net1ID = baseID + "02"
				net2ID = baseID + "01"
			}
		}
	}

	dmrPort := nonZeroInt(c.ServerPort, 62031)
	net2Port := nonZeroInt(c.DMRNet2Port, 62031)
	net2PW := nonEmpty(c.DMRNet2Pass, dmrFallbackPassword(c.DMRNet2Kind))
	net2Name := nonEmpty(c.DMRNet2Name, "DMR_Network_2")
	net2Kind := nonEmpty(c.DMRNet2Kind, "DMR")
	net2Mod := strings.ToUpper(strings.TrimSpace(c.DMRNet2Module))
	if len(net2Mod) != 1 || net2Mod[0] < 'A' || net2Mod[0] > 'Z' {
		net2Mod = "C"
	}

	var netSections strings.Builder
	if dual {
		if isXLX1 && !isXLX2 {
			xlxEnabled = 1
			xlxSlot = 2
			if isDuplex {
				rules := dmrNetRulesForSlot(net2Kind, 1, true)
				opts := buildDMROptions(net2Kind, tgs1, nil)
				netSections.WriteString(formatDMRNetworkSection(1, net2Name, net2ID, c.DMRNet2Address, net2Port, 62033, net2PW, net2Kind, rules, opts))
			} else if len(tgs1) > 0 {
				var rules []string
				toSlot := 1
				if strings.EqualFold(net2Kind, "TGIF") {
					toSlot = 2
				}
				for i, tg := range tgs1 {
					rules = append(rules, fmt.Sprintf("TGRewrite%d=2,%d,%d,%d,1", i, tg, toSlot, tg))
				}
				opts := buildDMROptions(net2Kind, tgs1, nil)
				netSections.WriteString(formatDMRNetworkSection(1, net2Name, net2ID, c.DMRNet2Address, net2Port, 62033, net2PW, net2Kind, rules, opts))
			}
		} else if isXLX2 && !isXLX1 {
			xlxEnabled = 1
			xlxFile, xlxStartup = xlxHosts(false, net2Name, "")
			xlxMod = net2Mod
			xlxPW = net2PW
			if isDuplex {
				xlxSlot = 1
			} else {
				xlxSlot = 2
			}
			rules := []string{"PassAllPC=2", "PassAllTG=2"}
			opts := buildDMROptions(c.NetworkKind, nil, tgs2)
			netSections.WriteString(formatDMRNetworkSection(1, name, net1ID, nonEmpty(c.ServerAddress, "7242.master.brandmeister.network"), dmrPort, 62033, pw, c.NetworkKind, rules, opts))
		} else {
			// Two independent non-XLX DMR systems (Primary on TS2, Network 2 on TS1)
			opts1 := buildDMROptions(c.NetworkKind, nil, tgs2)
			opts2 := buildDMROptions(net2Kind, tgs1, nil)
			rules1 := []string{"PassAllPC=2", "PassAllTG=2"}
			var rules2 []string
			if isDuplex {
				rules2 = dmrNetRulesForSlot(net2Kind, 1, true)
			} else if len(tgs1) > 0 {
				toSlot := 1
				if strings.EqualFold(net2Kind, "TGIF") {
					toSlot = 2
				}
				for i, tg := range tgs1 {
					rules2 = append(rules2, fmt.Sprintf("TGRewrite%d=2,%d,%d,%d,1", i, tg, toSlot, tg))
				}
			} else {
				rules2 = dmrNetRulesForSlot(net2Kind, 1, false)
			}
			// Put specific TG rewrite network FIRST on Simplex so matching TGs route cleanly before PassAllTG=2.
			if !isDuplex && len(tgs1) > 0 {
				netSections.WriteString(formatDMRNetworkSection(1, net2Name, net2ID, c.DMRNet2Address, net2Port, 62034, net2PW, net2Kind, rules2, opts2))
				netSections.WriteString(formatDMRNetworkSection(2, name, net1ID, nonEmpty(c.ServerAddress, "7242.master.brandmeister.network"), dmrPort, 62033, pw, c.NetworkKind, rules1, opts1))
			} else {
				netSections.WriteString(formatDMRNetworkSection(1, name, net1ID, nonEmpty(c.ServerAddress, "7242.master.brandmeister.network"), dmrPort, 62033, pw, c.NetworkKind, rules1, opts1))
				netSections.WriteString(formatDMRNetworkSection(2, net2Name, net2ID, c.DMRNet2Address, net2Port, 62034, net2PW, net2Kind, rules2, opts2))
			}
		}
	} else if isXLX1 {
		xlxEnabled = 1
		if isDuplex && c.DMRSlot == "1" {
			xlxSlot = 1
		} else {
			xlxSlot = 2
		}
		netSections.WriteString(fmt.Sprintf(`
[DMR Network 1]
Enabled=0
Name=%s
Id=%s
Address=%s
Port=%d
Local=62033
Password=%s
Location=1
Debug=0
PassAllPC=2
PassAllTG=2
`, name, net1ID, nonEmpty(c.ServerAddress, "7242.master.brandmeister.network"), dmrPort, iniPassword(pw)))
	} else {
		var rules []string
		if strings.EqualFold(c.NetworkKind, "TGIF") {
			if isDuplex && c.DMRSlot == "both" {
				rules = []string{"TGRewrite0=1,1,2,1,9999998", "SrcRewrite0=2,1,1,1,9999998", "PassAllPC=2", "PassAllTG=2"}
			} else if isDuplex && c.DMRSlot == "1" {
				rules = []string{"TGRewrite0=1,1,2,1,9999998", "SrcRewrite0=2,1,1,1,9999998"}
			} else {
				rules = []string{"PassAllPC=2", "PassAllTG=2"}
			}
		} else if !isDuplex {
			if c.DMRSlot == "1" {
				rules = dmrNetRulesForSlot(c.NetworkKind, 1, false)
			} else {
				rules = []string{"PassAllPC=2", "PassAllTG=2"}
			}
		} else {
			if c.DMRSlot == "1" || c.DMRSlot == "both" {
				rules = append(rules, "PassAllPC=1", "PassAllTG=1")
			}
			if c.DMRSlot == "2" || c.DMRSlot == "both" {
				rules = append(rules, "PassAllPC=2", "PassAllTG=2")
			}
		}
		opts := buildDMROptions(c.NetworkKind, tgs1, tgs2)
		netSections.WriteString(formatDMRNetworkSection(1, name, net1ID, nonEmpty(c.ServerAddress, "7242.master.brandmeister.network"), dmrPort, 62033, pw, c.NetworkKind, rules, opts))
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
Address=127.0.0.1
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
URL=https://pu2pny-v2.local

[XLX Network]
Enabled=%d
Id=%s
File=%s
Port=%d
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
%s
[Dynamic TG Control]
Enable=1

[Remote Commands]
Enable=0
`, baseID, voiceLangCode("dmr"), cs, c.RXHz, c.TXHz, ccVal, duplex, slot1, slot2,
		c.Latitude, c.Longitude, nonEmpty(c.Location, "PU2PNY-V2"),
		xlxEnabled, baseID, xlxFile, xlxPort, iniPassword(xlxPW), xlxSlot, xlxStartup, xlxMod,
		netSections.String())
	return writeFileAtomicSync(filepath.Join(mmdvmDir, "DMRGateway.ini"), []byte(ini), 0o600)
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
	// YSFGateway quits when FCS is enabled and DNS does not answer (always the case right
	// after power-on), so FCS is only enabled when an FCS room is the chosen server.
	fcsOn := boolInt(strings.HasPrefix(startup, "FCS"))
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
Enable=%d
Rooms=%s
Port=42001

[GPSD]
Enable=0
Address=127.0.0.1
Port=2947

[Remote Commands]
Enable=0
`, c.Callsign, suffix, c.DMRID, wiresxPass, c.RXHz, c.TXHz, c.Latitude, c.Longitude, nonEmpty(c.Location, "PU2PNY-V2"),
		startup, hostsJSON, fcsOn, fcsFile)
	return os.WriteFile(filepath.Join(mmdvmDir, "YSFGateway.ini"), []byte(ini), 0o644)
}

func writeDGIdGatewayINI(c Config) error {
	dgid := c.DGID
	if dgid == 0 {
		if p, ok := c.Profiles["YSF"]; ok && p.DGID > 0 {
			dgid = p.DGID
		}
	}
	// DGIdGateway finds the server by its name, in the same list of YSFGateway.
	_ = writeYSFHostsJSON(&c)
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

[YSF Network]
Hosts=%s
RFHangTime=10
NetHangTime=10
Debug=0

[DGId=%d]
Type=YSF
Static=1
Local=42020
Name=%s
`, c.Callsign, c.DMRID, filepath.Join(hostsDataDir(), "YSFHosts.json"), dgid, canonicalYSFStartup(c.ServerName))
	return os.WriteFile(filepath.Join(mmdvmDir, "DGIdGateway.ini"), []byte(ini), 0o644)
}

func writeDStarGatewayCFG(c Config) error {
	syncDStarAudioIntoHosts()
	applyDStarManual(c)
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
description2=Hotspot
url=https://pu2pny-v2.local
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
	hostsJSON, hostsFile := digitalHosts("P25Hosts.json", c), filepath.Join(hostsDataDir(), "P25Hosts.txt")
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
HostsFile2=%s
ReloadTime=60
Static=%s
RFHangTime=120
NetHangTime=60
Debug=0
`, c.Callsign, voiceLangCode("p25"), hostsJSON, hostsFile, startup)
	return os.WriteFile(filepath.Join(mmdvmDir, "P25Gateway.ini"), []byte(ini), 0o644)
}

func writeNXDNGatewayINI(c Config) error {
	hostsJSON, hostsFile := digitalHosts("NXDNHosts.json", c), filepath.Join(hostsDataDir(), "NXDNHosts.txt")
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
HostsFile2=%s
ReloadTime=60
Static=%s
RFHangTime=120
NetHangTime=60
Debug=0
`, c.Callsign, voiceLangCode("nxdn"), hostsJSON, hostsFile, startup)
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
	hosts1, hosts2 := m17Hosts(c)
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
HostsFile2=%s
ReloadTime=60
Startup=%s
Revert=0
Debug=0
`, c.Callsign, voiceLangCode("m17"), hosts1, hosts2, startup)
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
		Access      string  `json:"access"`
		Allowed     *string `json:"allowed_calls"`
		NXDNID      *int   `json:"nxdn_id"`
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
		c.Public, c.SemiPublic = *in.Public, false
	}
	resp := map[string]any{"ok": true}
	if in.Allowed != nil {
		calls, invalid := parseAllowedCalls(*in.Allowed)
		if len(invalid) > 0 {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "Confira estes indicativos: " + strings.Join(invalid, ", ")})
			return
		}
		c.AllowedCalls = calls
	}
	if in.NXDNID != nil {
		if *in.NXDNID < 1 || *in.NXDNID > maxNXDNID {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "O ID NXDN vai de 1 a 65519."})
			return
		}
		c.NXDNID = *in.NXDNID
	}
	switch in.Access {
	case "":
	case "public", "private", "semi":
		c.Public, c.SemiPublic = in.Access == "public", in.Access == "semi"
		if c.SemiPublic && len(c.AllowedCalls) == 0 {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "Digite pelo menos um indicativo autorizado."})
			return
		}
	default:
		writeJSON(w, 400, map[string]any{"ok": false, "error": "modo de acesso inválido"})
		return
	}
	if accessMode(c) == "semi" {
		if _, unresolved := dmrIDsForCalls(c.AllowedCalls); len(unresolved) > 0 {
			resp["unresolved"] = unresolved
		}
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
	resp["config"] = configAsMap()
	writeJSON(w, 200, resp)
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
		"dmr_slot1_tgs":      p.DMRSlot1TGs,
		"dmr_slot2_tgs":      p.DMRSlot2TGs,
		"dmr_net2_enabled":   p.DMRNet2Enabled,
		"dmr_net2_name":      p.DMRNet2Name,
		"dmr_net2_address":   p.DMRNet2Address,
		"dmr_net2_port":      p.DMRNet2Port,
		"dmr_net2_pass_set":  p.DMRNet2Pass != "",
		"dmr_net2_kind":      p.DMRNet2Kind,
		"dmr_net2_module":    p.DMRNet2Module,
		"dmr_net2_essid":     p.DMRNet2ESSID,
		"essid":              p.ESSID,
		"dgid":               p.DGID,
		"nac":                nonZeroInt(p.NAC, 293),
		"ran":                nonZeroInt(p.RAN, 1),
		"talker_alias":       p.TalkerAlias,
		"manual":             p.Manual,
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
					DMRSlot1TGs: c.DMRSlot1TGs, DMRSlot2TGs: c.DMRSlot2TGs,
					DMRNet2Enabled: c.DMRNet2Enabled, DMRNet2Name: c.DMRNet2Name, DMRNet2Address: c.DMRNet2Address,
					DMRNet2Port: c.DMRNet2Port, DMRNet2Pass: c.DMRNet2Pass, DMRNet2Kind: c.DMRNet2Kind,
					DMRNet2Module: c.DMRNet2Module, DMRNet2ESSID: c.DMRNet2ESSID,
					ESSID: c.ESSID, DGID: c.DGID, NAC: c.NAC, RAN: c.RAN, TalkerAlias: c.TalkerAlias, Manual: c.Manual,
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
		DMRSlot1TGs    string `json:"dmr_slot1_tgs"`
		DMRSlot2TGs    string `json:"dmr_slot2_tgs"`
		DMRNet2Enabled bool   `json:"dmr_net2_enabled"`
		DMRNet2Name    string `json:"dmr_net2_name"`
		DMRNet2Address string `json:"dmr_net2_address"`
		DMRNet2Port    int    `json:"dmr_net2_port"`
		DMRNet2Pass    string `json:"dmr_net2_password"`
		DMRNet2Kind    string `json:"dmr_net2_kind"`
		DMRNet2Module  string `json:"dmr_net2_module"`
		DMRNet2ESSID   string `json:"dmr_net2_essid"`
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
		Manual         bool   `json:"manual"`
		Slot           int    `json:"slot"` // action "slot": keeps it as profile 1 to 9
		SlotName       string `json:"slot_name"`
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
		writeJSON(w, 200, map[string]any{"ok": true, "message": "Protocolo " + proto + " ativado."})
		return
	}

	if in.Action != "" && in.Action != "save" && in.Action != "apply" && in.Action != "slot" {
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
	if rxHz == 0 && strings.TrimSpace(in.RXMHz) != "" {
		// something was typed and not understood: never keep the old frequency in silence
		writeJSON(w, 400, map[string]any{"ok": false, "error": "frequência RX inválida; informe em MHz (ex.: 438.800) ou Hz"})
		return
	}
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
	} else {
		if variant, _, _ := detectedModemVariant(); variant == "simplex" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "Sua placa MMDVM detectada é Simplex (1 receptor/transmissor) e opera apenas em modo Hotspot (Simplex)."})
			return
		}
		if txHz < 1000000 || txHz > 1300000000 {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "frequência TX inválida para modo repetidora"})
			return
		}
		if txHz == rxHz {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "Modo Duplex exige frequências RX e TX diferentes (ex.: RX 434.000 e TX 439.000 MHz). Para usar frequência única na placa Dual, escolha Hotspot (Simplex)."})
			return
		}
	}
	in.ServerAddress = strings.TrimSpace(in.ServerAddress)
	if in.Manual {
		p := ProtocolProfile{ServerName: in.ServerName, ServerAddress: in.ServerAddress, ServerPort: in.ServerPort, NetworkKind: in.NetworkKind}
		if err := checkManual(proto, &p); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		in.ServerName, in.ServerAddress, in.ServerPort, in.NetworkKind = p.ServerName, p.ServerAddress, p.ServerPort, p.NetworkKind
		if in.DGID < 0 || in.DGID > 99 {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "o DG-ID vai de 0 a 99"})
			return
		}
	}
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
		if in.DMRSlot != "1" && in.DMRSlot != "2" && in.DMRSlot != "both" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "slot DMR deve ser 1, 2 ou both (TS1 + TS2)"})
			return
		}
	}
	pass := in.ServerPassword
	if pass == "" {
		pass = in.Password
	}
	if proto == "DMR" { // a space copied together with the key is not part of it
		if ownKeyNetwork(in.NetworkKind, in.ServerAddress) != "" {
			pass = strings.TrimSpace(pass)
			in.ServerPassword = strings.TrimSpace(in.ServerPassword)
		}
		if ownKeyNetwork(in.DMRNet2Kind, in.DMRNet2Address) != "" {
			in.DMRNet2Pass = strings.TrimSpace(in.DMRNet2Pass)
		}
	}
	if pass == "" {
		if prev, ok := c.Profiles[proto]; ok {
			if prev.ServerAddress == in.ServerAddress || !in.Manual && (proto != "DMR" || sameServerKey(prev.NetworkKind, prev.ServerAddress, in.NetworkKind, in.ServerAddress)) { // a password never goes to another server
				pass = prev.ServerPassword
			}
		} else if c.Protocol == proto && (c.ServerAddress == in.ServerAddress || !in.Manual && (proto != "DMR" || sameServerKey(c.NetworkKind, c.ServerAddress, in.NetworkKind, in.ServerAddress))) {
			pass = c.ServerPassword
		}
		if pass == "" && proto == "DMR" && !in.Manual && in.Action != "slot" {
			pass = defaultDMRPassword(in.NetworkKind) // else the key of the previous server would stay in use
		}
	}
	net2Pass := in.DMRNet2Pass
	if net2Pass == "" {
		if prev, ok := c.Profiles[proto]; ok {
			if sameServerKey(prev.DMRNet2Kind, prev.DMRNet2Address, in.DMRNet2Kind, in.DMRNet2Address) {
				net2Pass = prev.DMRNet2Pass
			}
		} else if c.Protocol == proto && sameServerKey(c.DMRNet2Kind, c.DMRNet2Address, in.DMRNet2Kind, in.DMRNet2Address) {
			net2Pass = c.DMRNet2Pass
		}
	}
	if proto == "DMR" && in.Action != "slot" {
		msg := missingServerKey(in.NetworkKind, in.ServerAddress, pass)
		if msg == "" && in.DMRNet2Enabled && in.DMRSlot == "both" {
			msg = missingServerKey(in.DMRNet2Kind, in.DMRNet2Address, net2Pass)
		}
		if msg != "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": msg})
			return
		}
	}
	net2Mod := strings.ToUpper(strings.TrimSpace(in.DMRNet2Module))
	if net2Mod != "" && (len(net2Mod) != 1 || net2Mod[0] < 'A' || net2Mod[0] > 'Z') {
		net2Mod = "C"
	}
	ta := c.TalkerAlias
	if in.TalkerAlias != nil {
		ta = *in.TalkerAlias
	}
	if in.Public != nil {
		c.Public, c.SemiPublic = *in.Public, false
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
	slot1TGs := joinTGList(parseTGList(in.DMRSlot1TGs))
	slot2TGs := joinTGList(parseTGList(in.DMRSlot2TGs))
	prof := ProtocolProfile{
		Protocol: proto, RXHz: rxHz, TXHz: txHz, UseMode: mode,
		ServerName: in.ServerName, ServerAddress: in.ServerAddress, ServerPort: in.ServerPort,
		ServerPassword: pass, NetworkKind: in.NetworkKind, Module: in.Module,
		DStarLocalMod: localMod, ColorCode: in.ColorCode, DMRSlot: in.DMRSlot,
		DMRSlot1TGs: slot1TGs, DMRSlot2TGs: slot2TGs,
		DMRNet2Enabled: in.DMRNet2Enabled, DMRNet2Name: strings.TrimSpace(in.DMRNet2Name),
		DMRNet2Address: strings.TrimSpace(in.DMRNet2Address), DMRNet2Port: in.DMRNet2Port,
		DMRNet2Pass: net2Pass, DMRNet2Kind: strings.TrimSpace(in.DMRNet2Kind),
		DMRNet2Module: net2Mod, DMRNet2ESSID: strings.TrimSpace(in.DMRNet2ESSID),
		ESSID: strings.TrimSpace(in.ESSID), DGID: in.DGID,
		NAC: nonZeroInt(in.NAC, 293), RAN: nonZeroInt(in.RAN, 1), TalkerAlias: ta, Manual: in.Manual,
	}
	if in.Action == "slot" {
		storeSlot(w, c, in.Slot, in.SlotName, prof, in.ServerPassword, in.DMRNet2Pass, in.Activate != nil && *in.Activate)
		return
	}
	before := marshalCompact(loadConfig())
	c.Profiles[proto] = prof

	shouldActivate := true
	if in.Activate != nil {
		shouldActivate = *in.Activate
	}
	if shouldActivate || c.Protocol == "" || c.Protocol == proto {
		applyProfileToConfig(&c, prof)
		// Saving the protocol in use changes what the panel shows as in use, so the radio has to
		// follow. Before R39 it stayed on the old server (TGIF) under the name of the new one.
		shouldActivate = shouldActivate || marshalCompact(c) != before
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
			"message": "Perfil " + proto + " salvo e ativado.",
		})
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"changed": false,
		"active":  false,
		"message": "Perfil " + proto + " salvo.",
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
	c.DMRSlot1TGs = p.DMRSlot1TGs
	c.DMRSlot2TGs = p.DMRSlot2TGs
	c.DMRNet2Enabled = p.DMRNet2Enabled
	c.DMRNet2Name = p.DMRNet2Name
	c.DMRNet2Address = p.DMRNet2Address
	c.DMRNet2Port = p.DMRNet2Port
	if p.DMRNet2Pass != "" {
		c.DMRNet2Pass = p.DMRNet2Pass
	}
	c.DMRNet2Kind = p.DMRNet2Kind
	c.DMRNet2Module = p.DMRNet2Module
	c.DMRNet2ESSID = p.DMRNet2ESSID
	c.ESSID = p.ESSID
	c.DGID = p.DGID
	if p.NAC > 0 {
		c.NAC = p.NAC
	}
	if p.RAN > 0 {
		c.RAN = p.RAN
	}
	c.TalkerAlias = p.TalkerAlias
	c.Manual = p.Manual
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
