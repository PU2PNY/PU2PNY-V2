package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Commands sent with the owner's radio to change the mode, or to call one of nine saved
// servers ("memories", which may be of any mode). Changing reflector or module inside the
// current mode is already done by the gateways themselves (D-Star URCALL, DMR private
// call to 64xxx/68xxx, C4FM Wires-X and DG-ID).
//
//	             mode           memory
//	D-Star  UR   DMR, YSF...    MEM1..MEM9
//	DMR     call 9001..9005     9011..9019   (private call only)
//	P25/NXDN TG  9001..9005     9011..9019
//	C4FM  DG-ID  91..95         81..89       (99 turns the hotspot off)
//
// Direct calls, only while they are on in the panel:
//
//	             contact        answer       hang up
//	D-Star  UR   DIR1..DIR9     SIM          FIM
//	DMR     call 9021..9029     9010         9000
//	C4FM  DG-ID  71..79         80           90
//
// POCSAG, FM and M17 are left out on purpose: there would be no way back by radio.

var rfCmdModes = []string{"DMR", "DSTAR", "YSF", "P25", "NXDN"}

const rfMemories = 9

type memorySlot struct {
	Name    string          `json:"name"`
	Profile ProtocolProfile `json:"profile"`
}

type rfCommandState struct {
	Off   bool                  `json:"off"`
	Slots map[string]memorySlot `json:"slots"`
}

type rfCommand struct {
	Mode    string
	Memory  int
	Contact int
	Direct  string // answer or hangup
}

var (
	rfCmdMu    sync.Mutex
	rfCmdBusy  atomic.Bool
	rfCmdTail  = 1500 * time.Millisecond
	rfCmdLimit = 2 * liveMaxCall
	rfCmdApply = restartRadio
)

func loadRFCommands() rfCommandState {
	s := rfCommandState{}
	_ = json.Unmarshal([]byte(readFile(setupStatePath("memories.json"))), &s)
	if s.Slots == nil {
		s.Slots = map[string]memorySlot{}
	}
	return s
}

func saveRFCommands(s rfCommandState) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return writeSetupState("memories.json", b)
}

// parseRFCommand reads the destination of a transmission received by radio.
func parseRFCommand(mode, dst, dgid string, group bool) (rfCommand, bool) {
	number := func(n, modes, mems int) (rfCommand, bool) {
		if i := n - modes; i >= 1 && i <= len(rfCmdModes) {
			return rfCommand{Mode: rfCmdModes[i-1]}, true
		}
		if i := n - mems; i >= 1 && i <= rfMemories {
			return rfCommand{Memory: i}, true
		}
		return rfCommand{}, false
	}
	switch mode {
	case "DSTAR":
		d := strings.ToUpper(strings.TrimSpace(dst))
		if d == "C4FM" {
			d = "YSF"
		}
		for _, m := range rfCmdModes {
			if d == m {
				return rfCommand{Mode: m}, true
			}
		}
		if n, err := strconv.Atoi(strings.TrimPrefix(d, "MEM")); err == nil && len(d) == 4 && strings.HasPrefix(d, "MEM") && n >= 1 {
			return rfCommand{Memory: n}, true
		}
	case "YSF":
		if n, err := strconv.Atoi(dgid); err == nil {
			return number(n, 90, 80)
		}
	case "DMR":
		if n, err := strconv.Atoi(dst); err == nil && !group {
			return number(n, 9000, 9010)
		}
	case "P25", "NXDN":
		if n, err := strconv.Atoi(dst); err == nil {
			return number(n, 9000, 9010)
		}
	}
	return rfCommand{}, false
}

// parseDirectCommand reads the destinations of the Direct calls.
func parseDirectCommand(mode, dst, dgid string, group bool) (rfCommand, bool) {
	number := func(text string, contacts, answer, hangup int) (rfCommand, bool) {
		n, err := strconv.Atoi(text)
		switch {
		case err != nil:
		case n == answer:
			return rfCommand{Direct: "answer"}, true
		case n == hangup:
			return rfCommand{Direct: "hangup"}, true
		case n > contacts && n <= contacts+9:
			return rfCommand{Contact: n - contacts}, true
		}
		return rfCommand{}, false
	}
	switch mode {
	case "DSTAR":
		d := strings.ToUpper(strings.TrimSpace(dst))
		switch {
		case d == "SIM":
			return rfCommand{Direct: "answer"}, true
		case d == "FIM":
			return rfCommand{Direct: "hangup"}, true
		case len(d) == 4 && strings.HasPrefix(d, "DIR") && d[3] >= '1' && d[3] <= '9':
			return rfCommand{Contact: int(d[3] - '0')}, true
		}
	case "YSF":
		return number(dgid, 70, 80, 90)
	case "DMR":
		if !group {
			return number(dst, 9020, 9010, 9000)
		}
	}
	return rfCommand{}, false
}

func runDirectCommand(cmd rfCommand) (string, bool) {
	n := direct.get()
	if n == nil {
		return "a chamada direta está desligada", false
	}
	switch {
	case cmd.Direct == "answer":
		if err := n.Answer(true); err != nil {
			return err.Error(), false
		}
		return "chamada atendida", true
	case cmd.Direct == "hangup":
		n.mu.Lock()
		talking := n.session != nil
		n.mu.Unlock()
		if !talking {
			_ = n.Answer(false)
			return "chamada recusada", true
		}
		n.Hangup()
		return "chamada encerrada", true
	}
	d := loadDirectStore()
	if cmd.Contact > len(d.Contacts) {
		return fmt.Sprintf("contato %d vazio", cmd.Contact), false
	}
	who := d.Contacts[cmd.Contact-1].Callsign
	if err := n.Call([]string{who}, ""); err != nil {
		return err.Error(), false
	}
	return "chamando " + who, true
}

func isOwnerCall(c Config, call, dmrID string) bool {
	own, id := strings.TrimSpace(c.Callsign), strings.TrimSpace(c.DMRID)
	return (own != "" && strings.EqualFold(strings.TrimSpace(call), own)) || (id != "" && dmrID != "" && strings.HasPrefix(dmrID, id))
}

// currentProfile is what is on the air now, ready to be kept as a memory.
func currentProfile(c Config) ProtocolProfile {
	return ProtocolProfile{
		Protocol: c.Protocol, RXHz: c.RXHz, TXHz: c.TXHz, UseMode: c.UseMode,
		ServerName: c.ServerName, ServerAddress: c.ServerAddress, ServerPort: c.ServerPort,
		ServerPassword: c.ServerPassword, NetworkKind: c.NetworkKind, Module: c.Module,
		DStarLocalMod: c.DStarLocalMod, ColorCode: c.ColorCode, DMRSlot: c.DMRSlot,
		DMRSlot1TGs: c.DMRSlot1TGs, DMRSlot2TGs: c.DMRSlot2TGs,
		DMRNet2Enabled: c.DMRNet2Enabled, DMRNet2Name: c.DMRNet2Name, DMRNet2Address: c.DMRNet2Address,
		DMRNet2Port: c.DMRNet2Port, DMRNet2Pass: c.DMRNet2Pass, DMRNet2Kind: c.DMRNet2Kind,
		DMRNet2Module: c.DMRNet2Module, DMRNet2ESSID: c.DMRNet2ESSID,
		ESSID: c.ESSID, DGID: c.DGID, NAC: c.NAC, RAN: c.RAN, TalkerAlias: c.TalkerAlias, Manual: c.Manual,
	}
}

// runRFCommand waits for the operator to release the PTT and then changes. It answers
// whether anything changed, for the log and the tests.
func runRFCommand(cmd rfCommand) (string, bool) {
	if !waitRadioFree() {
		return "ninguém soltou o PTT a tempo, nada mudou", false
	}
	if cmd.Direct != "" || cmd.Contact > 0 {
		return runDirectCommand(cmd)
	}
	c := loadConfig()
	var p ProtocolProfile
	what := cmd.Mode
	if cmd.Memory > 0 {
		m, ok := loadRFCommands().Slots[strconv.Itoa(cmd.Memory)]
		if !ok {
			return fmt.Sprintf("perfil %d vazio", cmd.Memory), false
		}
		p, what = m.Profile, fmt.Sprintf("perfil %d (%s)", cmd.Memory, m.Name)
		if currentProfile(c) == p && linkedTo(c, p) {
			return what + " já estava ativa", false
		}
	} else {
		if c.Protocol == cmd.Mode {
			return cmd.Mode + " já estava ativo", false
		}
		var ok bool
		if p, ok = c.Profiles[cmd.Mode]; !ok || p.RXHz == 0 {
			return cmd.Mode + " ainda não foi configurado no painel", false
		}
	}
	if err := activateProfile(p); err != nil {
		return "não foi possível salvar", false
	}
	return "trocado para " + what, true
}

// waitRadioFree returns true after the radio has been silent for rfCmdTail. A call may
// last as long as MMDVM-Host allows, and another one may start right after it.
func waitRadioFree() bool {
	limit := time.Now().Add(rfCmdLimit)
	free := time.Now()
	for time.Now().Before(limit) {
		if callActive() {
			free = time.Now()
		} else if time.Since(free) >= rfCmdTail {
			return true
		}
		time.Sleep(rfCmdTail/30 + time.Millisecond)
	}
	return false
}

// linkedTo tells whether the gateway really is on the server of the profile: by radio the
// operator may have gone to another one, and then calling the memory has to bring it back.
func linkedTo(c Config, p ProtocolProfile) bool {
	l, name := gatewayLinkFor(c)
	return l.State == linkConnected &&
		(l.Module == "" || strings.EqualFold(l.Module, p.Module)) &&
		(name == "" || strings.Contains(strings.ToUpper(p.ServerName), strings.ToUpper(name)))
}

func activateProfile(p ProtocolProfile) error {
	c := loadConfig()
	applyProfileToConfig(&c, p)
	// applyProfileToConfig keeps the previous password when there is none; here the
	// previous one belongs to another server.
	c.ServerPassword, c.DMRNet2Pass = p.ServerPassword, p.DMRNet2Pass
	c.Profiles[p.Protocol] = p
	if err := saveConfig(c); err != nil {
		return err
	}
	rfCmdApply()
	return nil
}

// noteRFCommand is called when a transmission starts on the radio side. It answers true
// when that transmission is a command, which is not a destination to be shown.
func noteRFCommand(c Config, mode, call, dmrID, dst, dgid string, group bool) bool {
	cmd, ok := parseRFCommand(mode, dst, dgid, group)
	if !ok && direct.get() != nil {
		cmd, ok = parseDirectCommand(mode, dst, dgid, group)
	}
	if !ok || !isOwnerCall(c, call, dmrID) || loadRFCommands().Off {
		return false
	}
	if rfCmdBusy.CompareAndSwap(false, true) {
		go func() {
			defer rfCmdBusy.Store(false)
			msg, _ := runRFCommand(cmd)
			netLog("comando pelo rádio: %s", msg)
		}()
	}
	return true
}

// slotServer names the server, with the module only where there is one.
func slotServer(p ProtocolProfile) string {
	if p.Protocol == "DSTAR" || p.Protocol == "M17" || (p.Protocol == "DMR" && isXLX(p.NetworkKind, p.ServerName)) {
		return strings.TrimSpace(p.ServerName + " " + p.Module)
	}
	return p.ServerName
}

// slotName is what the operator wrote, or the server when nothing was written.
func slotName(name string, p ProtocolProfile) string {
	r := []rune(cleanText(strings.ReplaceAll(name, "\n", " ")))
	if len(r) == 0 {
		r = []rune(slotServer(p))
	}
	return string(r[:minInt(len(r), 24)])
}

// storeSlot keeps the configuration of the page as one of the nine profiles, without
// touching what is on the air, unless it was asked to use it now.
func storeSlot(w http.ResponseWriter, c Config, n int, name string, p ProtocolProfile, pass, net2 string, use bool) {
	fail := func(code int, msg string) { writeJSON(w, code, map[string]any{"ok": false, "error": msg}) }
	if n < 1 || n > rfMemories {
		fail(400, "escolha um perfil de 1 a 9")
		return
	}
	usable := false
	for _, m := range rfCmdModes {
		usable = usable || m == p.Protocol
	}
	if !usable {
		fail(409, "os perfis funcionam em DMR, D-Star, C4FM, P25 e NXDN")
		return
	}
	rfCmdMu.Lock()
	defer rfCmdMu.Unlock()
	s := loadRFCommands()
	// A password left blank is kept only for the same server: it never goes to another one.
	p.ServerPassword, p.DMRNet2Pass = pass, net2
	for _, old := range []ProtocolProfile{s.Slots[strconv.Itoa(n)].Profile, c.Profiles[p.Protocol], currentProfile(c)} {
		if old.Protocol != p.Protocol {
			continue
		}
		if p.ServerPassword == "" && sameServerKey(old.NetworkKind, old.ServerAddress, p.NetworkKind, p.ServerAddress) {
			p.ServerPassword = old.ServerPassword
		}
		if p.DMRNet2Pass == "" && sameServerKey(old.DMRNet2Kind, old.DMRNet2Address, p.DMRNet2Kind, p.DMRNet2Address) {
			p.DMRNet2Pass = old.DMRNet2Pass
		}
	}
	if p.Protocol == "DMR" {
		msg := missingServerKey(p.NetworkKind, p.ServerAddress, p.ServerPassword)
		if msg == "" && p.DMRNet2Enabled && p.DMRSlot == "both" {
			msg = missingServerKey(p.DMRNet2Kind, p.DMRNet2Address, p.DMRNet2Pass)
		}
		if msg != "" {
			fail(400, msg)
			return
		}
	}
	s.Slots[strconv.Itoa(n)] = memorySlot{Name: slotName(name, p), Profile: p}
	if saveRFCommands(s) != nil {
		fail(500, "não foi possível salvar")
		return
	}
	msg := fmt.Sprintf("Perfil %d salvo.", n)
	if use {
		go func() { _ = activateProfile(p) }()
		msg = fmt.Sprintf("Perfil %d salvo e ativado.", n)
	}
	writeJSON(w, 200, map[string]any{"ok": true, "active": use, "message": msg})
}

func rfCommandsHandler(w http.ResponseWriter, r *http.Request) {
	reply := func(msg string) {
		s, now := loadRFCommands(), currentProfile(loadConfig())
		slots := []map[string]any{}
		for i := 1; i <= rfMemories; i++ {
			if m, ok := s.Slots[strconv.Itoa(i)]; ok {
				slots = append(slots, map[string]any{"n": i, "name": m.Name, "protocol": m.Profile.Protocol,
					"server": slotServer(m.Profile), "rx_hz": m.Profile.RXHz,
					"active": now == m.Profile, "profile": sanitizeProfile(m.Profile)})
			}
		}
		writeJSON(w, 200, map[string]any{"ok": true, "enabled": !s.Off, "slots": slots, "max": rfMemories, "message": msg})
	}
	if r.Method == http.MethodGet {
		reply("")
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
		Action  string `json:"action"`
		Enabled bool   `json:"enabled"`
		N       int    `json:"n"`
		Name    string `json:"name"`
	}
	fail := func(code int, msg string) { writeJSON(w, code, map[string]any{"ok": false, "error": msg}) }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in) != nil {
		fail(400, "pedido inválido")
		return
	}
	if in.Action != "toggle" && (in.N < 1 || in.N > rfMemories) {
		fail(400, "escolha um perfil de 1 a 9")
		return
	}
	rfCmdMu.Lock()
	defer rfCmdMu.Unlock()
	s, key, msg := loadRFCommands(), strconv.Itoa(in.N), ""
	switch in.Action {
	case "toggle":
		s.Off = !in.Enabled
		msg = map[bool]string{true: "Comandos pelo rádio ligados.", false: "Comandos pelo rádio desligados."}[in.Enabled]
	case "store":
		c := loadConfig()
		usable := false
		for _, m := range rfCmdModes {
			usable = usable || m == c.Protocol
		}
		if !usable || c.RXHz == 0 {
			fail(409, "ative antes um servidor de DMR, D-Star, C4FM, P25 ou NXDN")
			return
		}
		p := currentProfile(c)
		s.Slots[key] = memorySlot{Name: slotName(in.Name, p), Profile: p}
		msg = fmt.Sprintf("Perfil %d salvo.", in.N)
	case "delete":
		delete(s.Slots, key)
		msg = fmt.Sprintf("Perfil %d apagado.", in.N)
	case "use":
		m, ok := s.Slots[key]
		if !ok {
			fail(404, "perfil vazio")
			return
		}
		go func() { _ = activateProfile(m.Profile) }()
		reply("Trocando para " + m.Name + ".")
		return
	default:
		fail(400, "ação inválida")
		return
	}
	if saveRFCommands(s) != nil {
		fail(500, "não foi possível salvar")
		return
	}
	reply(msg)
}
