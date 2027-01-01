package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

// Display manager for PU2PNY-V2 Universal:
// Supports Nextion (modem via MQTT OR USB/serial via ON7LDS NextionDriver PTY),
// OLED (I2C SSD1306/SH1106 via ArduiPi_OLED), LED (status LEDs), HD44780, LCDproc, and TFTSurenoo.
// Enforces strict single-owner port arbitration: never lets two processes share a serial port.
// 100% aligned with panel/display.html payload and response fields.

type DisplayConfig struct {
	Type           string `json:"type"`                      // none, nextion, oled, led, hd44780, lcdproc, tft
	ScreenType     string `json:"screen_type,omitempty"`     // alias (oled, led, nextion, hd44780, lcdproc, tft)
	Enabled        bool   `json:"enabled"`                   // Nextion/Display enabled
	Renderer       string `json:"renderer,omitempty"`        // always mmdvmhost-native (Padrão MMDVM)
	ModelProfile   string `json:"model_profile,omitempty"`   // e.g. auto, nextion-24, nextion-35, oled-ssd1306, oled-sh1106
	Resolution     string `json:"resolution,omitempty"`      // e.g. 128x64, 320x240, 480x320
	Connection     string `json:"connection"`                // modem, usb, i2c, network, spi
	Port           string `json:"port"`                      // /dev/ttyUSB0, modem, i2c-1, localhost
	Speed          int    `json:"speed"`                     // 9600 or 115200
	Layout         int    `json:"layout"`                    // 0=G4KLX, 2=ON7LDS, 3=ON7LDS DIY
	UseNextionDrv  bool   `json:"use_nextion_drv"`           // true for ON7LDS NextionDriver PTY on USB/serial
	Brightness     int    `json:"brightness"`                // 0-100
	IdleBrightness int    `json:"idle_brightness"`           // 0-100
	Rotation       int    `json:"rotation"`                  // 0, 90, 180, 270
	Rotate         bool   `json:"rotate"`                    // true when Rotation == 180 or 270
	Invert         bool   `json:"invert"`
	MMDVMInfo      bool   `json:"mmdvm_info"`
	ShowCPUInfo    bool   `json:"show_cpu_info"`             // Show CPU %, Temp °C, IPv4 alongside MMDVM
	OLEDType       int    `json:"oled_type"`                 // 3=SSD1306 128x64 I2C, 6=SH1106 128x64 I2C
	Scroll         bool   `json:"scroll"`
	Motion         bool   `json:"motion,omitempty"`          // OLED with movement, chosen in the panel (R39)
	LogoSaver      bool   `json:"logo_saver"`
	ScreenOnMin    int    `json:"screen_on_min"`             // minutes lit without calls; 0 = always
	ScreenOnSec    int    `json:"screen_on_sec,omitempty"`   // same, when it is not a whole number of minutes
	HD44780Rows    int    `json:"hd44780_rows,omitempty"`    // 2 or 4
	HD44780Cols    int    `json:"hd44780_cols,omitempty"`    // 16 or 20
	HD44780Addr    string `json:"hd44780_addr,omitempty"`    // 0x20, 0x27, 0x3F
	LCDprocHost    string `json:"lcdproc_host,omitempty"`    // localhost
	LCDprocPort    int    `json:"lcdproc_port,omitempty"`    // 13666
	TFTLayout      int    `json:"tft_layout,omitempty"`      // 0 or 1
	DualOLED       bool   `json:"dual_oled,omitempty"`       // Run OLED I2C simultaneously with Nextion via MQTT
}

func displayConfigPath() string { return setupStatePath("display.json") }

func defaultDisplayConfig() DisplayConfig {
	return DisplayConfig{
		Type:           "none",
		ScreenType:     "none",
		Renderer:       "mmdvmhost-native",
		Connection:     "modem",
		Port:           "modem",
		Speed:          9600,
		Layout:         3,
		UseNextionDrv:  true,
		Brightness:     80,
		IdleBrightness: 20,
		Rotation:       0,
		MMDVMInfo:      true,
		ShowCPUInfo:    true,
		OLEDType:       3,
		Scroll:         false,
		LogoSaver:      true,
		HD44780Rows:    2,
		HD44780Cols:    16,
		HD44780Addr:    "0x27",
		LCDprocHost:    "localhost",
		LCDprocPort:    13666,
	}
}

func normalizeDisplayConfig(d *DisplayConfig) {
	// Always use standard MMDVM renderer (pu2pny-modern-v2 removed per operator decision)
	d.Renderer = "mmdvmhost-native"
	// The OLED stays still unless the owner chose movement. "scroll" alone may come from an
	// old version, when nobody had chosen it.
	d.Scroll = d.Motion && d.Type != "nextion"
	t := strings.ToLower(strings.TrimSpace(d.Type))
	st := strings.ToLower(strings.TrimSpace(d.ScreenType))
	if t == "" && st != "" {
		t = st
	}
	if t == "" {
		t = "none"
	}
	d.Type = t
	d.ScreenType = t
	if d.Rotation == 180 || d.Rotation == 270 {
		d.Rotate = true
	} else if d.Rotate && d.Rotation == 0 {
		d.Rotation = 180
	}
	if d.Speed == 0 {
		d.Speed = 9600
	}
	if d.Brightness < 0 || d.Brightness > 100 {
		d.Brightness = 80
	}
	if !validScreenTime(d.ScreenOnMin) {
		d.ScreenOnMin = 0
	}
	if d.ScreenOnSec != 0 && !validScreenSeconds(d.ScreenOnSec) {
		d.ScreenOnSec = 0
	}
	// The panel has one brightness: the idle page uses it too, or the choice would last
	// only until the first conversation.
	d.IdleBrightness = d.Brightness
	if d.OLEDType == 0 {
		d.OLEDType = 3
	}
	if d.HD44780Rows != 2 && d.HD44780Rows != 4 {
		d.HD44780Rows = 2
	}
	if d.HD44780Cols != 16 && d.HD44780Cols != 20 {
		d.HD44780Cols = 16
	}
	if strings.TrimSpace(d.HD44780Addr) == "" {
		d.HD44780Addr = "0x27"
	}
	if strings.TrimSpace(d.LCDprocHost) == "" {
		d.LCDprocHost = "localhost"
	}
	if d.LCDprocPort <= 0 || d.LCDprocPort > 65535 {
		d.LCDprocPort = 13666
	}
	if d.Type == "nextion" && d.Enabled && d.Connection == "" {
		d.Connection = "modem"
	}
}

func loadDisplayConfig() DisplayConfig {
	d := defaultDisplayConfig()
	if b, err := os.ReadFile(displayConfigPath()); err == nil {
		_ = json.Unmarshal(b, &d)
	}
	normalizeDisplayConfig(&d)
	return d
}

func saveDisplayConfig(d DisplayConfig) error {
	normalizeDisplayConfig(&d)
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	if err := writeSetupState("display.json", b); err != nil {
		return err
	}
	return writeDisplayConfigs(d)
}

func detectDisplays() map[string]any {
	oledDetected := false
	oledAddr := ""
	prof := currentBoardProfile()
	i2cDev, i2cNum := detectI2CBus()
	if _, err := os.Stat(i2cDev); err != nil {
		// Load hardware I2C controller (Allwinner i2c-mv64xxx / Raspberry Pi i2c-bcm2835) + i2c-dev on demand
		for _, mod := range prof.I2CModules {
			_ = runOut("modprobe " + mod + " 2>/dev/null || true")
		}
		i2cDev, i2cNum = detectI2CBus()
	}
	// Scan preferred bus first, then any remaining board I2C candidates until an OLED is found
	scanOrder := append([]string{i2cDev}, prof.I2CCandidates...)
	seenBus := map[string]bool{}
	for _, dev := range scanOrder {
		if dev == "" || seenBus[dev] {
			continue
		}
		seenBus[dev] = true
		if _, err := os.Stat(dev); err != nil {
			continue
		}
		num := strings.TrimPrefix(filepath.Base(dev), "i2c-")
		out := runOut("i2cdetect -y " + num + " 2>/dev/null")
		if strings.Contains(out, " 3c ") || strings.Contains(out, " 3c\n") {
			oledDetected, oledAddr, i2cDev, i2cNum = true, "0x3C", dev, num
			break
		} else if strings.Contains(out, " 3d ") || strings.Contains(out, " 3d\n") {
			oledDetected, oledAddr, i2cDev, i2cNum = true, "0x3D", dev, num
			break
		}
	}
	_ = i2cNum
	usbPorts := []string{}
	for _, pat := range []string{"/dev/ttyUSB*", "/dev/ttyACM*"} {
		matches, _ := filepath.Glob(pat)
		for _, m := range matches {
			usbPorts = append(usbPorts, m)
		}
	}

	ledModel := "MMDVM_HS / Raspberry Pi Status LEDs"
	if prof.Family == "orangepi" {
		ledModel = "MMDVM_HS / Orange Pi Status LEDs"
	}

	displaysList := []map[string]any{
		{
			"class":      "oled",
			"model":      "SSD1306/SH1106 I2C",
			"resolution": "128x64",
			"transport":  strings.TrimSpace(i2cDev + " " + oledAddr),
			"detected":   oledDetected,
		},
		{
			"class":      "nextion",
			"model":      "Nextion (Modem/USB)",
			"resolution": "auto",
			"transport":  nonEmpty(strings.Join(usbPorts, ","), "modem"),
			"detected":   len(usbPorts) > 0,
		},
		{
			"class":      "led",
			"model":      ledModel,
			"resolution": "status",
			"transport":  "hardware",
			"detected":   true,
		},
	}

	return map[string]any{
		"displays": displaysList,
		"oled": map[string]any{
			"detected": oledDetected,
			"bus":      i2cDev,
			"address":  oledAddr,
		},
		"nextion": map[string]any{
			"usb_ports":       usbPorts,
			"modem_supported": true,
		},
		"supported": []string{"none", "nextion", "oled", "led", "hd44780", "lcdproc", "tft"},
	}
}

func displayRuntimeMap(d DisplayConfig) map[string]any {
	active := procAlive("MMDVM-Display") || (d.Type == "led")
	state := "waiting"
	if active {
		state = "configured"
	} else if d.Type != "" && d.Type != "none" {
		state = "configured"
	}
	driver := "MMDVM-Display"
	if d.Type == "led" {
		driver = "MMDVM_HS LED"
	} else if procAlive("NextionDriver-pu2pny") {
		driver = "NextionDriver ON7LDS + MMDVM-Display"
	}
	return map[string]any{
		"active":             active,
		"physical_confirmed": active && d.Type != "none",
		"type":               d.Type,
		"screen_type":        d.ScreenType,
		"connection":         d.Connection,
		"port":               d.Port,
		"layout":             d.Layout,
		"resolution":         d.Resolution,
		"integration":        d.Connection,
		"driver":             driver,
		"writer":             driver,
		"brightness":         d.Brightness,
		"idle_brightness":    d.IdleBrightness,
		"rotation":           d.Rotation,
		"rotate":             d.Rotate,
		"state":              state,
		"nextion_driver":     procAlive("NextionDriver-pu2pny"),
	}
}

// nextionNeedsTransparentData returns true when Nextion is attached to the modem header
// using ON7LDS L3 DIY (PD0DIB) mode, which routes NextionDriver through MMDVM-Host UDP
// Transparent Data (SendFrameType=1, zero serial port contention).
func nextionNeedsTransparentData(d DisplayConfig) bool {
	normalizeDisplayConfig(&d)
	if d.Type != "nextion" {
		return false
	}
	nxPort := strings.TrimSpace(d.Port)
	isModem := d.Connection == "modem" || isBoardModemSerialPort(nxPort)
	return isModem && d.Layout == 3
}

// writeDisplayConfigs renders MMDVM-Display.ini (and NextionDriver.ini when ON7LDS L3 modem
// TransparentData or ON7LDS USB/serial is selected), guaranteeing that two programs NEVER
// open the same physical serial port.
func writeDisplayConfigs(d DisplayConfig) error {
	return writeDisplayConfigsWithConfig(d, loadConfig())
}

func writeDisplayConfigsWithConfig(d DisplayConfig, c Config) error {
	normalizeDisplayConfig(&d)
	if err := os.MkdirAll(mmdvmDir, 0o755); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(mmdvmDir, "enable.display"))
	_ = os.Remove(filepath.Join(mmdvmDir, "enable.display-oled"))
	_ = os.Remove(filepath.Join(mmdvmDir, "enable.nextiondriver"))

	t := strings.ToLower(strings.TrimSpace(d.Type))
	if t == "" || t == "none" || t == "dummy" || t == "led" {
		// LED mode relies on MMDVM_HS hardware LEDs (no external display process needed)
		return nil
	}

	// Single-owner serial guard: NEVER let NextionDriver open the modem UART directly!
	// - Modem + G4KLX (L0) / ON7LDS (L2): MMDVM-Display uses Port=modem via MQTT host/display-in.
	// - Modem + ON7LDS L3 DIY (PD0DIB): NextionDriver uses Port=modem via UDP TransparentData (SendFrameType=1)
	//   and exposes PTY /run/2pny-nextiondriver/ttyNextionDriver for MMDVM-Display (proven ON7LDS/PY3NZ flow).
	// - USB-TTL dedicated (/dev/ttyUSB0): NextionDriver owns /dev/ttyUSB0 and exposes PTY for MMDVM-Display.
	nxPort := strings.TrimSpace(d.Port)
	useNxDrv := false
	nxDrvPort := nxPort
	dispNextionPort := nxPort
	useTransparent := false

	if t == "nextion" {
		isModem := d.Connection == "modem" || isBoardModemSerialPort(nxPort)
		if isModem {
			if d.Layout == 3 {
				useNxDrv = true
				useTransparent = true
				nxDrvPort = "modem"
				dispNextionPort = "/run/2pny-nextiondriver/ttyNextionDriver"
			} else {
				dispNextionPort = "modem"
				useNxDrv = false
			}
		} else if d.UseNextionDrv && (d.Layout == 2 || d.Layout == 3) {
			useNxDrv = true
			nxDrvPort = nxPort
			dispNextionPort = "/run/2pny-nextiondriver/ttyNextionDriver"
		}
	}

	dispType := "Dummy"
	switch t {
	case "nextion":
		dispType = "Nextion"
	case "oled":
		dispType = "OLED"
	case "hd44780":
		dispType = "HD44780"
	case "lcdproc":
		dispType = "LCDproc"
	case "tft", "tftsurenoo":
		dispType = "TFTSurenoo"
	default:
		return nil
	}

	ini := fmt.Sprintf(`[General]
Display=%s
TemperatureInF=0
Daemon=0

[Log]
MQTTLevel=1
DisplayLevel=1

[MQTT]
Host=127.0.0.1
Port=1883
Keepalive=60
Auth=0
Name=display
HostMQTTName=host
InfoMQTTName=info
HostConfName=MMDVM-Host

[Nextion]
Port=%s
Speed=%d
Brightness=%d
IdleBrightness=%d
DisplayClock=1
UTC=0
ScreenLayout=%d

[OLED]
Type=%d
Brightness=%d
Invert=%d
Scroll=%d
Rotate=%d
Cast=0
LogoScreensaver=%d

[HD44780]
Rows=%d
Columns=%d
I2CAddress=%s
DisplayClock=1
UTC=0

[LCDproc]
Address=%s
Port=%d
DimOnIdle=0
DisplayClock=1
UTC=0

[TFT Surenoo]
Port=%s
Brightness=%d
ScreenLayout=%d
`,
		dispType,
		nonEmpty(dispNextionPort, "modem"), d.Speed, d.Brightness, d.IdleBrightness, d.Layout,
		d.OLEDType, d.Brightness, boolInt(d.Invert), boolInt(d.Scroll), boolInt(d.Rotate), boolInt(d.LogoSaver),
		d.HD44780Rows, d.HD44780Cols, nonEmpty(d.HD44780Addr, "0x27"),
		nonEmpty(d.LCDprocHost, "localhost"), nonZeroInt(d.LCDprocPort, 13666),
		nonEmpty(nxPort, "modem"), d.Brightness, d.TFTLayout,
	)

	if err := os.WriteFile(filepath.Join(mmdvmDir, "MMDVM-Display.ini"), []byte(ini), 0o644); err != nil {
		return err
	}
	touchFlag("enable.display")

	if useNxDrv {
		rxHz := c.RXHz
		if rxHz == 0 {
			rxHz = 433500000
		}
		txHz := c.TXHz
		if txHz == 0 {
			txHz = rxHz
		}
		nxIni := fmt.Sprintf(`[Info]
RXFrequency=%d
TXFrequency=%d
Location=%s

[D-Star]
Enable=%d

[DMR]
Enable=%d

[System Fusion]
Enable=%d

[P25]
Enable=%d

[NXDN]
Enable=%d

[M17]
Enable=%d

[D-Star Network]
Enable=%d

[DMR Network]
Enable=%d

[System Fusion Network]
Enable=%d

[P25 Network]
Enable=%d

[NXDN Network]
Enable=%d

[M17 Network]
Enable=%d

[Nextion]
Port=/run/2pny-nextiondriver/ttyNextionDriver
ScreenLayout=%d
DisplayTempInFahrenheit=0

[Transparent Data]
Enable=%d
RemoteAddress=127.0.0.1
RemotePort=40094
LocalPort=40095
SendFrameType=1

[NextionDriver]
Port=%s
LogLevel=2
DataFilesPath=%s/
GroupsFile=groups.txt
DMRidFile=DMRIds.dat
RemoveDim=0
SleepWhenInactive=0
ShowProgressBar=1
WaitForLan=0
CheckFrequency=0
`,
			rxHz, txHz, nonEmpty(c.Location, "PU2PNY-V2"),
			protoOn(c.Protocol, "DSTAR"), protoOn(c.Protocol, "DMR"), protoOn(c.Protocol, "YSF"),
			protoOn(c.Protocol, "P25"), protoOn(c.Protocol, "NXDN"), protoOn(c.Protocol, "M17"),
			protoOn(c.Protocol, "DSTAR"), protoOn(c.Protocol, "DMR"), protoOn(c.Protocol, "YSF"),
			protoOn(c.Protocol, "P25"), protoOn(c.Protocol, "NXDN"), protoOn(c.Protocol, "M17"),
			d.Layout, boolInt(useTransparent), nxDrvPort, hostsDataDir(),
		)
		if err := os.WriteFile(filepath.Join(mmdvmDir, "NextionDriver.ini"), []byte(nxIni), 0o644); err != nil {
			return err
		}
		touchFlag("enable.nextiondriver")
	}
	if t == "nextion" && d.DualOLED {
		oledIni := fmt.Sprintf(`[General]
Display=OLED
TemperatureInF=0
Daemon=0

[Log]
MQTTLevel=1
DisplayLevel=1

[MQTT]
Host=127.0.0.1
Port=1883
Keepalive=60
Auth=0
Name=display-oled
HostMQTTName=host
InfoMQTTName=info
HostConfName=MMDVM-Host

[OLED]
Type=%d
Brightness=%d
Invert=%d
Scroll=%d
Rotate=%d
Cast=0
LogoScreensaver=%d
`, d.OLEDType, d.Brightness, boolInt(d.Invert), boolInt(d.Scroll), boolInt(d.Rotate), boolInt(d.LogoSaver))
		if err := os.WriteFile(filepath.Join(mmdvmDir, "MMDVM-Display-OLED.ini"), []byte(oledIni), 0o644); err != nil {
			return err
		}
		touchFlag("enable.display-oled")
	}
	return nil
}

func displayDetectionHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && !requireOrigin(w, r) {
		return
	}
	d := loadDisplayConfig()
	det := displaysNow(r.Method == http.MethodPost)
	det["ok"] = true
	if r.Method == http.MethodPost {
		nx := probeModemNextion()
		det["nextion_modem"] = nx
		if nx.Found {
			go redrawIdle()
		}
		if nx.Found {
			for _, x := range det["displays"].([]map[string]any) {
				if x["class"] == "nextion" {
					x["detected"], x["model"], x["resolution"] = true, nonEmpty(nx.Model, "Nextion"), nonEmpty(nx.Size, "auto")
				}
			}
		}
	}
	det["config"] = d
	det["runtime"] = displayRuntimeMap(d)
	det["state"] = displayRuntimeMap(d)["state"]
	writeJSON(w, 200, det)
}

func displayOverrideHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		d := loadDisplayConfig()
		writeJSON(w, 200, map[string]any{
			"ok":            true,
			"type":          d.Type,
			"screen_type":   d.ScreenType,
			"enabled":       d.Enabled,
			"renderer":      "mmdvmhost-native",
			"model_profile": d.ModelProfile,
			"resolution":    d.Resolution,
			"layout":        d.Layout,
			"rotation":      d.Rotation,
			"brightness":    d.Brightness,
			"mmdvm_info":    d.MMDVMInfo,
			"show_cpu_info": d.ShowCPUInfo,
			"config":        d,
			"runtime":       displayRuntimeMap(d),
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
	in := loadDisplayConfig()
	var raw map[string]any
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&raw) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "configuração de display inválida"})
		return
	}
	b, _ := json.Marshal(raw)
	_ = json.Unmarshal(b, &in)
	if st, ok := raw["screen_type"].(string); ok && strings.TrimSpace(st) != "" {
		in.ScreenType = strings.ToLower(strings.TrimSpace(st))
		in.Type = in.ScreenType
	}
	in.Renderer = "mmdvmhost-native"
	if err := saveDisplayConfig(in); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao salvar configuração de display"})
		return
	}
	go applyDisplay(in)
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"config":  in,
		"runtime": displayRuntimeMap(in),
		"message": "Display configurado.",
	})
}

// applyDisplay restarts the radio with the saved screen. MMDVM-Host.ini is regenerated so
// [Transparent Data] stays synced with NextionDriver modem mode.
func applyDisplay(cfg DisplayConfig) {
	if c := loadConfig(); c.Callsign != "" {
		_ = os.WriteFile(filepath.Join(mmdvmDir, "MMDVM-Host.ini"), []byte(renderMMDVMHostINI(c)), 0o644)
	}
	restartRadio()
	time.Sleep(2 * time.Second)
	publishDisplayInfoMQTT()
	if cfg.Type == "nextion" && cfg.Connection == "modem" {
		confirmNextion(cfg)
	}
}

// confirmNextion writes the layout and the screen model on the screen for a few seconds.
// Only layout 3 has an opening page of its own (the one from NextionDriver); the others go
// straight to the idle page, and nothing told the operator that the choice was applied.
func confirmNextion(cfg DisplayConfig) {
	name := map[int]string{0: "G4KLX", 2: "ON7LDS L2", 3: "ON7LDS L3"}[cfg.Layout]
	time.Sleep(3 * time.Second) // the display program finishes drawing the idle page
	if name == "" || callActive() {
		return
	}
	nx := probeModemNextion()
	if !nx.Found {
		netLog("tela: layout %s aplicado, mas a Nextion não respondeu na placa MMDVM", name)
		redrawIdle()
		return
	}
	netLog("tela: layout %s aplicado, Nextion %s respondeu", name, nonEmpty(nx.Model, "sem modelo"))
	if callActive() {
		return
	}
	nxSend(nextionFrame(fmt.Sprintf(`t0.txt="%s"`, name)))
	nxSend(nextionFrame(fmt.Sprintf(`t1.txt="%s"`, nonEmpty(nx.Model, "Nextion"))))
	time.Sleep(nxConfirmShow)
	if callActive() { // the call page is up, and the idle page is redrawn after it
		return
	}
	c := loadConfig()
	nxSend(nextionFrame(fmt.Sprintf(`t0.txt="%s/%s"`, nonEmpty(c.Callsign, "PU2PNY"), nonEmpty(c.DMRID, "0"))))
	nxSend(nextionFrame(nxIdleNew))
	redrawIdle()
}

// redrawIdle puts the idle page back on the screen, complete and with the saved brightness.
// The drawing program only draws it when it starts and after a conversation: any question
// or test that reloads the page would leave it empty until somebody talked.
var redrawIdle = func() {
	d := loadDisplayConfig()
	if d.Type == "none" || d.Type == "led" || callActive() || directHeld.Load() || screenIsDark() || !nxHostOn() {
		return
	}
	if d.Type == "nextion" && (d.Connection == "modem" || d.Port == "modem") {
		nxSend(nxFrameEnd) // clears a half-typed command
	}
	// Only this: the program already has frequency and address, and each page takes more than
	// one second to go by the 9600 bps wire. Asking twice would fill its queue.
	mqttPublish("host/json", []byte(`{"MMDVM":{"mode":"idle"}}`))
}

var redrawTurn atomic.Int64

// screenAfterRadio is called when the radio comes back, whatever the reason.
func screenAfterRadio() {
	turn := redrawTurn.Add(1)
	go func() {
		for _, w := range []time.Duration{4 * time.Second, 8 * time.Second} { // slow boards need the second
			time.Sleep(w)
			if redrawTurn.Load() != turn || radioBusy.Load() > 0 {
				return
			}
			redrawIdle()
		}
	}()
}

// screenProgramsMissing tells if some drawing program of the chosen screen is not running.
func screenProgramsMissing() bool {
	on := func(flag string) bool { _, err := os.Stat(filepath.Join(mmdvmDir, flag)); return err == nil }
	return on("enable.display") && !procAlive("MMDVM-Display") || on("enable.nextiondriver") && !procAlive("NextionDriver-pu2pny")
}

// keepScreenPrograms brings back a drawing program that ended. The radio is not touched.
func keepScreenPrograms(next *time.Time, wait *time.Duration) {
	if time.Now().Before(*next) {
		return
	}
	*next = time.Now().Add(20 * time.Second)
	if radioBusy.Load() > 0 || !nxHostOn() || !screenProgramsMissing() {
		return
	}
	*wait = min(max(*wait*2, 30*time.Second), 10*time.Minute)
	*next = time.Now().Add(*wait)
	netLog("tela: o programa que desenha parou; ligando de novo com a configuração salva")
	_, _ = run(20*time.Second, "/usr/local/sbin/pu2pny-radio", "display")
	screenAfterRadio()
}

var nxConfirmShow = 5 * time.Second

func callActive() bool {
	liveMu.Lock()
	defer liveMu.Unlock()
	return liveActive != nil
}

func nextionFrame(cmd string) []byte {
	b := make([]byte, 0, len(cmd)+3)
	b = append(b, cmd...)
	b = append(b, 0xFF, 0xFF, 0xFF)
	return b
}

// sendNextionModemFlush sends a clean Nextion UART parser flush (\xff\xff\xff) plus
// immediate brightness/page/callsign/IP commands via MMDVM-Host's MQTT host/display-in bridge.
// Safe even when MMDVM-Display is running (serialized by MMDVM-Host's m_txSerialData queue).
func sendNextionModemFlush(c Config, d DisplayConfig) {
	dim := d.Brightness
	if dim < 20 || dim > 100 {
		dim = 80
	}
	ip := "10.43.0.1"
	for _, ifc := range []string{"eth0", apIface} {
		if ips := ipv4Of(ifc); len(ips) > 0 {
			ip = strings.Split(ips[0], "/")[0]
			break
		}
	}
	call := nonEmpty(c.Callsign, "PU2PNY")
	dmrID := nonEmpty(c.DMRID, "0")
	cmds := [][]byte{
		{0xFF, 0xFF, 0xFF},
		nextionFrame("bkcmd=0"),
		nextionFrame("page MMDVM"),
		nextionFrame(fmt.Sprintf("dim=%d", dim)),
		nextionFrame(fmt.Sprintf(`t0.txt="%s/%s"`, call, dmrID)),
		nextionFrame(fmt.Sprintf(`t3.txt="%s"`, ip)),
	}
	for _, frame := range cmds {
		mqttPublish("host/display-in", frame)
		time.Sleep(90 * time.Millisecond)
	}
}

func tailLines(path string, n int) string {
	raw := strings.TrimSpace(readFile(path))
	if raw == "" {
		return ""
	}
	lines := strings.Split(raw, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

var logClockRx = regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d:\d\d(\.\d+)?`)

// tailLines2 is for the report: a message repeated hundreds of times becomes one line, so
// that what came before it is not lost.
func tailLines2(path string, n int) string {
	var out []string
	last, times := "", 0
	flush := func() {
		if times > 1 {
			out = append(out, fmt.Sprintf("   (repetida %d vezes)", times))
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(readFile(path)), "\n") {
		if strings.Contains(line, "audio sequence no.") || strings.Contains(line, "raw RSSI:") {
			continue // one line for each 20 ms of voice hides everything else
		}
		same := logClockRx.ReplaceAllString(line, "")
		if same == last {
			times++
			continue
		}
		flush()
		last, times = same, 1
		out = append(out, line)
	}
	flush()
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return strings.Join(out, "\n")
}

func displayTestHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	d := loadDisplayConfig()
	c := loadConfig()
	hostAlive := procAlive("MMDVM-Host")
	dispAlive := procAlive("MMDVM-Display")
	nxAlive := procAlive("NextionDriver-pu2pny")

	feedScreen(c, true)
	sent := false
	msg := ""
	if d.Type == "nextion" && d.Connection == "modem" {
		if !hostAlive {
			msg = "MMDVM-Host está parado — ative o rádio primeiro em Protocolos ou Sistema."
		} else {
			sendNextionModemFlush(c, d)
			sent = true
			go func() { time.Sleep(4 * time.Second); redrawIdle() }()
			if dispAlive {
				msg = "Comandos Nextion (flush + page MMDVM + dim + indicativo/IP) enviados via MMDVM-Host -> modem UART (9600 bps)."
			} else {
				msg = "Comandos Nextion enviados via modem, mas MMDVM-Display não está rodando. Verifique o log abaixo e clique em Salvar e Aplicar Display."
			}
		}
	} else if d.Type == "nextion" {
		msg = fmt.Sprintf("Nextion em porta USB (%s): verifique o cabo TX/RX e o log do MMDVM-Display / NextionDriver abaixo.", nonEmpty(d.Port, "/dev/ttyUSB0"))
	} else {
		msg = fmt.Sprintf("Display configurado como %s (MMDVM-Display %s).", d.Type, map[bool]string{true: "ativo", false: "parado"}[dispAlive])
	}

	writeJSON(w, 200, map[string]any{
		"ok":                   true,
		"sent":                 sent,
		"message":              msg,
		"mmdvm_host_active":    hostAlive,
		"mmdvm_display_active": dispAlive,
		"nextion_drv_active":   nxAlive,
		"config":               d,
		"display_log":          tailLines("/var/log/mmdvm-display.log", 20),
		"host_log":             tailLines("/var/log/mmdvmhost.log", 15),
		"nextion_drv_log":      tailLines("/var/log/nextiondriver.log", 15),
	})
}
