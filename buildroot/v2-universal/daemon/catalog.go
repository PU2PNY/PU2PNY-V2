package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Native Go server catalog, hostfiles refresher, protocol status, and BER calibration
// for PU2PNY-V2 Universal. Supports ALL 8 radio protocols (DMR, DSTAR, YSF/C4FM/DG-ID,
// P25, NXDN, POCSAG/DAPNET, M17, FM) plus APRS, with built-in offline seeds and live
// public hostfile synchronization into /var/lib/pu2pny/hosts/.

var (
	hostsSeedDir = envOr("PU2PNY_HOSTS_SEED_DIR", "/usr/local/share/pu2pny/hosts")
	catalogMu    sync.Mutex
	xlxIdentRx   = regexp.MustCompile(`^[0-9A-Z]{3}$`)
	digitsRx     = regexp.MustCompile(`\d{2,7}`)
)

type ServerEntry struct {
	Name            string   `json:"name"`
	ID              string   `json:"id,omitempty"`
	Address         string   `json:"address"`
	Port            int      `json:"port"`
	Kind            string   `json:"kind"`
	Priority        int      `json:"priority"`
	Description     string   `json:"description,omitempty"`
	DefaultModule   string   `json:"default_module,omitempty"`
	Modules         []string `json:"modules,omitempty"`
	DefaultTG       int      `json:"default_tg,omitempty"`
	DefaultPassword string   `json:"default_password,omitempty"`
	PasswordLabel   string   `json:"password_label,omitempty"`
	PasswordReq     bool     `json:"password_required,omitempty"`
	ModuleSupported bool     `json:"module_supported,omitempty"`
	ESSIDSupported  bool     `json:"essid_supported,omitempty"`
}

func hostsDataDir() string {
	return filepath.Join(setupDataDir, "hosts")
}

func azLetters() []string {
	out := make([]string, 26)
	for i := 0; i < 26; i++ {
		out[i] = string(rune('A' + i))
	}
	return out
}

func seedCatalog(proto string) []ServerEntry {
	az := azLetters()
	switch proto {
	case "DMR":
		return []ServerEntry{
			{Name: "XLX026", ID: "026", Address: "82.152.175.30", Port: 62030, Kind: "XLX", Priority: 0, Description: "XLX026 Brasil", DefaultModule: "C", Modules: az, DefaultTG: 6, DefaultPassword: "passw0rd", ModuleSupported: true},
			{Name: "BM_7242_Brazil", ID: "7242", Address: "7242.master.brandmeister.network", Port: 62031, Kind: "BrandMeister", Priority: 1, Description: "BrandMeister Brasil (7242)", PasswordLabel: "BrandMeister Hotspot Security", PasswordReq: true, ESSIDSupported: true},
			{Name: "BM_3102_United_States", ID: "3102", Address: "3102.master.brandmeister.network", Port: 62031, Kind: "BrandMeister", Priority: 5, Description: "BrandMeister USA (3102)", PasswordLabel: "BrandMeister Hotspot Security", PasswordReq: true, ESSIDSupported: true},
			{Name: "BM_3103_United_States", ID: "3103", Address: "3103.master.brandmeister.network", Port: 62031, Kind: "BrandMeister", Priority: 6, Description: "BrandMeister USA (3103)", PasswordLabel: "BrandMeister Hotspot Security", PasswordReq: true, ESSIDSupported: true},
			{Name: "BM_2681_Portugal", ID: "2681", Address: "2681.master.brandmeister.network", Port: 62031, Kind: "BrandMeister", Priority: 7, Description: "BrandMeister Portugal (2681)", PasswordLabel: "BrandMeister Hotspot Security", PasswordReq: true, ESSIDSupported: true},
			{Name: "BM_2141_Spain", ID: "2141", Address: "2141.master.brandmeister.network", Port: 62031, Kind: "BrandMeister", Priority: 8, Description: "BrandMeister Espanha (2141)", PasswordLabel: "BrandMeister Hotspot Security", PasswordReq: true, ESSIDSupported: true},
			{Name: "TGIF_Network", ID: "31665", Address: "tgif.network", Port: 62031, Kind: "TGIF", Priority: 10, Description: "TGIF Network", DefaultPassword: "passw0rd", PasswordLabel: "TGIF Security Key", ESSIDSupported: true},
			{Name: "HotspotDPX_Brasil", Address: "bra.hotspotdpx.com.br", Port: 62031, Kind: "DPX", Priority: 11, Description: "HotspotDPX Brasil", DefaultPassword: dpxPassword, ESSIDSupported: true},
			{Name: "FreeDMR_Brasil", ID: "724", Address: "br.freedmr.uk", Port: 62031, Kind: "FreeDMR", Priority: 12, Description: "FreeDMR Brasil", DefaultPassword: "passw0rd", ESSIDSupported: true},
			{Name: "DMR+_IPSC2_Brazil", ID: "7240", Address: "ipsc2.dmrbrasil.net", Port: 55555, Kind: "DMR+", Priority: 15, Description: "DMR+ IPSC2 Brasil", DefaultPassword: "PASSWORD", ESSIDSupported: true},
		}
	case "DSTAR":
		return []ServerEntry{
			{Name: "XLX026", ID: "026", Address: "82.152.175.30", Port: 0, Kind: "XLX", Priority: 0, Description: "XLX026 Brasil", DefaultModule: "D", Modules: az, ModuleSupported: true},
			{Name: "REF001", ID: "001", Address: "ref001.dstargateway.org", Port: 20001, Kind: "DPlus", Priority: 5, Description: "REF001 Worldwide", DefaultModule: "C", Modules: az, ModuleSupported: true},
			{Name: "REF018", ID: "018", Address: "ref018.dstargateway.org", Port: 20001, Kind: "DPlus", Priority: 6, Description: "REF018 Brasil / América do Sul", DefaultModule: "C", Modules: az, ModuleSupported: true},
			{Name: "REF030", ID: "030", Address: "ref030.dstargateway.org", Port: 20001, Kind: "DPlus", Priority: 7, Description: "REF030 USA", DefaultModule: "C", Modules: az, ModuleSupported: true},
			{Name: "XRF002", ID: "002", Address: "xrf002.openquad.net", Port: 30001, Kind: "DExtra", Priority: 10, Description: "XRF002 DExtra", DefaultModule: "A", Modules: az, ModuleSupported: true},
			{Name: "DCS001", ID: "001", Address: "dcs001.xreflector.net", Port: 30051, Kind: "DCS", Priority: 12, Description: "DCS001", DefaultModule: "C", Modules: az, ModuleSupported: true},
			{Name: "DCS018", ID: "018", Address: "dcs018.xreflector.net", Port: 30051, Kind: "DCS", Priority: 13, Description: "DCS018 Brasil", DefaultModule: "C", Modules: az, ModuleSupported: true},
		}
	case "YSF":
		return []ServerEntry{
			{Name: "BR-XLX026", ID: "72426", Address: "82.152.175.30", Port: 42000, Kind: "YSF", Priority: 0, Description: "YSF XLX026 Brasil"},
			{Name: "BR-YSF-BRASIL", ID: "72401", Address: "ysfbrasil.ddns.net", Port: 42000, Kind: "YSF", Priority: 1, Description: "YSF Brasil"},
			{Name: "US-AmericaLink", ID: "21493", Address: "americalink.ysfreflector.de", Port: 42000, Kind: "YSF", Priority: 5, Description: "AmericaLink YSF"},
			{Name: "YSF-Parrot", ID: "00001", Address: "127.0.0.1", Port: 42012, Kind: "YSF", Priority: 8, Description: "YSF Parrot (Teste Local)"},
			{Name: "FCS001", ID: "001", Address: "fcs001.xreflector.net", Port: 62500, Kind: "FCS", Priority: 10, Description: "FCS001 Reflector"},
			{Name: "FCS002", ID: "002", Address: "fcs002.xreflector.net", Port: 62500, Kind: "FCS", Priority: 11, Description: "FCS002 Reflector"},
			{Name: "DG-ID-Direct", ID: "00", Address: "82.152.175.30", Port: 42000, Kind: "DG-ID", Priority: 15, Description: "Modo DG-ID Direto (C4FM)"},
		}
	case "P25":
		return []ServerEntry{
			{Name: "10200 - Worldwide", ID: "10200", Address: "p25.reflector.ampr.org", Port: 41000, Kind: "P25", Priority: 0, Description: "P25 Worldwide 10200"},
			{Name: "10 - Parrot", ID: "10", Address: "127.0.0.1", Port: 42011, Kind: "P25", Priority: 2, Description: "P25 Parrot (Teste)"},
			{Name: "724 - Brasil", ID: "724", Address: "p25.dmrbrasil.net", Port: 41000, Kind: "P25", Priority: 3, Description: "P25 Brasil TG 724"},
		}
	case "NXDN":
		return []ServerEntry{
			{Name: "65000 - Worldwide", ID: "65000", Address: "nxdn.reflector.ampr.org", Port: 41400, Kind: "NXDN", Priority: 0, Description: "NXDN Worldwide 65000"},
			{Name: "10 - Parrot", ID: "10", Address: "127.0.0.1", Port: 42021, Kind: "NXDN", Priority: 2, Description: "NXDN Parrot (Teste)"},
			{Name: "724 - Brasil", ID: "724", Address: "nxdn.dmrbrasil.net", Port: 41400, Kind: "NXDN", Priority: 3, Description: "NXDN Brasil TG 724"},
		}
	case "POCSAG":
		return []ServerEntry{
			{Name: "DAPNET Principal", Address: "dapnet.afu.rwth-aachen.de", Port: 43434, Kind: "DAPNET", Priority: 0, Description: "DAPNET POCSAG Global", PasswordLabel: "DAPNET AuthKey", PasswordReq: true},
			{Name: "DAPNET DB0SDA", Address: "dapnet.db0sda.ampr.org", Port: 43434, Kind: "DAPNET", Priority: 5, Description: "DAPNET Backup DB0SDA", PasswordLabel: "DAPNET AuthKey", PasswordReq: true},
		}
	case "M17":
		return []ServerEntry{
			{Name: "M17-M17", ID: "M17", Address: "ref.m17.link", Port: 17000, Kind: "M17", Priority: 0, Description: "M17 Reflector Principal", DefaultModule: "C", Modules: az, ModuleSupported: true},
			{Name: "M17-BRA", ID: "BRA", Address: "m17-bra.m17.link", Port: 17000, Kind: "M17", Priority: 1, Description: "M17 Brasil", DefaultModule: "A", Modules: az, ModuleSupported: true},
			{Name: "M17-USA", ID: "USA", Address: "m17-usa.m17.link", Port: 17000, Kind: "M17", Priority: 5, Description: "M17 USA", DefaultModule: "A", Modules: az, ModuleSupported: true},
		}
	case "FM":
		return []ServerEntry{
			{Name: "FM / USRP Local", Address: "127.0.0.1", Port: 34001, Kind: "FM", Priority: 0, Description: "Bridge FMGateway / USRP local"},
		}
	case "APRS":
		return []ServerEntry{
			{Name: "APRS2 América do Sul", Address: "soam.aprs2.net", Port: 14580, Kind: "APRS-IS", Priority: 0, Description: "Pool regional Tier 2 América do Sul"},
			{Name: "APRS2 Rotate", Address: "rotate.aprs2.net", Port: 14580, Kind: "APRS-IS", Priority: 1, Description: "Balanceamento global Tier 2"},
			{Name: "Brasil APRS2", Address: "brazil.aprs2.net", Port: 14580, Kind: "APRS-IS", Priority: 2, Description: "Servidor APRS-IS Brasil"},
			{Name: "APRS2 América do Norte", Address: "noam.aprs2.net", Port: 14580, Kind: "APRS-IS", Priority: 10, Description: "Pool América do Norte"},
			{Name: "APRS2 Europa", Address: "euro.aprs2.net", Port: 14580, Kind: "APRS-IS", Priority: 10, Description: "Pool Europa"},
		}
	}
	return nil
}

func decorateServer(x ServerEntry) ServerEntry {
	switch x.Kind {
	case "BrandMeister":
		x.PasswordLabel = "BrandMeister Hotspot Security"
		x.PasswordReq = true
		x.ESSIDSupported = true
	case "XLX":
		if len(x.Modules) == 0 {
			x.Modules = azLetters()
		}
		if x.DefaultModule == "" {
			x.DefaultModule = "C"
		}
		if x.DefaultPassword == "" {
			x.DefaultPassword = "passw0rd"
		}
		x.ModuleSupported = true
	case "DAPNET":
		if x.PasswordLabel == "" {
			x.PasswordLabel = "DAPNET AuthKey"
		}
		x.PasswordReq = true
	case "TGIF":
		x.ESSIDSupported = true
		if x.PasswordLabel == "" {
			x.PasswordLabel = "TGIF Security Key"
		}
	case "FreeDMR", "DMR+", "HBLink", "DMR", "DPX":
		x.ESSIDSupported = true
	case "DPlus", "DExtra", "DCS", "M17":
		if len(x.Modules) == 0 {
			x.Modules = azLetters()
		}
		x.ModuleSupported = true
	}
	if x.Priority == 0 && !strings.EqualFold(x.Name, "XLX026") && !strings.Contains(strings.ToUpper(x.Name), "XLX026") &&
		!strings.HasPrefix(x.Name, "10200") && !strings.HasPrefix(x.Name, "65000") &&
		!strings.HasPrefix(x.Name, "DAPNET") && !strings.HasPrefix(x.Name, "M17-M17") &&
		!strings.HasPrefix(x.Name, "FM /") && !strings.HasPrefix(x.Name, "APRS2 América do Sul") {
		x.Priority = 50
	}
	return x
}

func readHostFileText(filename string) string {
	for _, dir := range []string{hostsDataDir(), hostsSeedDir} {
		if dir == "" {
			continue
		}
		p := filepath.Join(dir, filename)
		if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
			return string(b)
		}
	}
	return ""
}

func ensureHostsSeeded() {
	dst := hostsDataDir()
	_ = os.MkdirAll(dst, 0o755)
	entries, err := os.ReadDir(hostsSeedDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		target := filepath.Join(dst, e.Name())
		if st, err := os.Stat(target); err == nil && st.Size() > 0 {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(hostsSeedDir, e.Name())); err == nil {
			_ = os.WriteFile(target, b, 0o644)
		}
	}
}

func parseDMRHosts() []ServerEntry {
	var out []ServerEntry
	az := azLetters()
	for _, raw := range strings.Split(readHostFileText("DMR_Hosts.txt"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) < 5 {
			continue
		}
		name, ident, addr, pass, portStr := parts[0], parts[1], parts[2], parts[3], parts[4]
		port, err := strconv.Atoi(portStr)
		if err != nil || port <= 0 {
			continue
		}
		if name == "DMRGateway" || name == "DMR2YSF" || name == "DMR2NXDN" {
			continue
		}
		u := strings.ToUpper(name)
		kind := "DMR"
		switch {
		case strings.HasPrefix(u, "BM_"):
			kind = "BrandMeister"
		case strings.HasPrefix(u, "FREEDMR_") || strings.HasPrefix(u, "FD_"):
			kind = "FreeDMR"
		case strings.Contains(u, "TGIF"):
			kind = "TGIF"
		case strings.HasPrefix(u, "XLX_"):
			kind = "XLX"
		case strings.HasPrefix(u, "DMR+_") || strings.Contains(u, "IPSC2"):
			kind = "DMR+"
		case strings.HasPrefix(u, "HB_"):
			kind = "HBLink"
		}
		out = append(out, decorateServer(ServerEntry{
			Name: name, ID: ident, Address: addr, Port: port,
			DefaultPassword: pass, Kind: kind, Priority: 50,
			Description: strings.ReplaceAll(name, "_", " "),
		}))
	}
	for _, raw := range strings.Split(readHostFileText("XLXHosts.txt"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, ";")
		if len(parts) < 3 {
			continue
		}
		ident := strings.ToUpper(strings.TrimSpace(parts[0]))
		addr := strings.TrimSpace(parts[1])
		room, _ := strconv.Atoi(strings.TrimSpace(parts[2]))
		if !xlxIdentRx.MatchString(ident) || addr == "" {
			continue
		}
		mod := "C"
		if room >= 4001 && room <= 4026 {
			mod = string(rune('A' + (room - 4001)))
		}
		out = append(out, decorateServer(ServerEntry{
			Name: "XLX" + ident, ID: ident, Address: addr, Port: 62030,
			Kind: "XLX", Priority: 40, Description: "XLX " + ident,
			DefaultModule: mod, Modules: az, DefaultTG: 6, DefaultPassword: "passw0rd",
		}))
	}
	return out
}

func parseDStarHosts() []ServerEntry {
	var out []ServerEntry
	az := azLetters()
	if rawJSON := readHostFileText("DStar_Hosts.json"); rawJSON != "" {
		var obj struct {
			Reflectors []map[string]any `json:"reflectors"`
		}
		if json.Unmarshal([]byte(rawJSON), &obj) == nil {
			for _, row := range obj.Reflectors {
				name := strings.ToUpper(strings.TrimSpace(fmt.Sprint(row["name"])))
				addr := strings.TrimSpace(fmt.Sprint(row["ipv4"]))
				if addr == "" || addr == "<nil>" {
					addr = strings.TrimSpace(fmt.Sprint(row["address"]))
				}
				if name == "" || name == "<NIL>" || addr == "" || addr == "<nil>" {
					continue
				}
				kind := strings.TrimSpace(fmt.Sprint(row["reflector_type"]))
				switch {
				case strings.HasPrefix(name, "REF"):
					kind = "DPlus"
				case strings.HasPrefix(name, "XRF"):
					kind = "DExtra"
				case strings.HasPrefix(name, "DCS"):
					kind = "DCS"
				case strings.HasPrefix(name, "XLX"):
					kind = "XLX"
				}
				port := 0
				switch kind {
				case "DPlus":
					port = 20001
				case "DExtra":
					port = 30001
				case "DCS":
					port = 30051
				case "XLX":
					port = 0
				default:
					continue
				}
				defMod := "C"
				if name == "XLX026" {
					defMod = "D"
				}
				out = append(out, decorateServer(ServerEntry{
					Name: name, Address: addr, Port: port, Kind: kind, Priority: 50,
					Description: name, Modules: az, DefaultModule: defMod, ModuleSupported: true,
				}))
			}
		}
	}
	for _, spec := range []struct {
		file, kind, prefix string
		port               int
	}{
		{"DPlus_Hosts.txt", "DPlus", "REF", 20001},
		{"DExtra_Hosts.txt", "DExtra", "XRF", 30001},
		{"DCS_Hosts.txt", "DCS", "DCS", 30051},
	} {
		for _, raw := range strings.Split(readHostFileText(spec.file), "\n") {
			line := strings.TrimSpace(raw)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.Fields(strings.ReplaceAll(line, ";", " "))
			if len(parts) < 2 {
				continue
			}
			out = append(out, decorateServer(ServerEntry{
				Name: strings.ToUpper(parts[0]), Address: parts[1], Port: spec.port,
				Kind: spec.kind, Priority: 50, Description: spec.prefix + " " + parts[0],
				Modules: az, DefaultModule: "C", ModuleSupported: true,
			}))
		}
	}
	for _, raw := range strings.Split(readHostFileText("XLXHosts.txt"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, ";")
		if len(parts) < 2 {
			continue
		}
		ident := strings.ToUpper(strings.TrimSpace(parts[0]))
		addr := strings.TrimSpace(parts[1])
		if !xlxIdentRx.MatchString(ident) || addr == "" {
			continue
		}
		defMod := "A"
		if ident == "026" {
			defMod = "D"
		}
		out = append(out, decorateServer(ServerEntry{
			Name: "XLX" + ident, ID: ident, Address: addr, Port: 0,
			Kind: "XLX", Priority: 40, Description: "XLX " + ident,
			Modules: az, DefaultModule: defMod, ModuleSupported: true,
		}))
	}
	return out
}

func parseYSFHosts() []ServerEntry {
	var out []ServerEntry
	for _, raw := range strings.Split(readHostFileText("YSFHosts.txt"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, ";")
		if len(parts) < 5 {
			continue
		}
		port, err := strconv.Atoi(strings.TrimSpace(parts[4]))
		if err != nil || port <= 0 {
			continue
		}
		out = append(out, ServerEntry{
			ID: strings.TrimSpace(parts[0]), Name: strings.TrimSpace(parts[1]),
			Description: strings.TrimSpace(parts[2]), Address: strings.TrimSpace(parts[3]),
			Port: port, Kind: "YSF", Priority: 50,
		})
	}
	for _, raw := range strings.Split(readHostFileText("FCSHosts.txt"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Fields(strings.ReplaceAll(line, ";", " "))
		if len(parts) >= 2 {
			out = append(out, ServerEntry{
				Name: parts[0], Address: parts[1], Port: 62500, Kind: "FCS", Priority: 50, Description: parts[0],
			})
		}
	}
	return out
}

func parseSimpleHosts(filename, kind string) []ServerEntry {
	var out []ServerEntry
	az := azLetters()
	for _, raw := range strings.Split(readHostFileText(filename), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Fields(strings.ReplaceAll(line, ";", " "))
		if len(parts) < 3 {
			continue
		}
		port, err := strconv.Atoi(parts[2])
		if err != nil || port <= 0 {
			continue
		}
		ident := digitsRx.FindString(parts[0])
		e := ServerEntry{
			Name: parts[0], ID: ident, Address: parts[1], Port: port,
			Kind: kind, Priority: 50, Description: strings.ReplaceAll(parts[0], "_", " "),
		}
		if kind == "M17" {
			e.Modules = az
			e.DefaultModule = "A"
			e.ModuleSupported = true
		}
		out = append(out, e)
	}
	return out
}

func buildCatalog(proto, query string) (items []ServerEntry, total int, families []string) {
	proto = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(proto), "-", ""))
	if proto == "" {
		proto = "DMR"
	}
	var parsed []ServerEntry
	switch proto {
	case "DMR":
		parsed = parseDMRHosts()
	case "DSTAR":
		parsed = parseDStarHosts()
	case "YSF":
		parsed = parseYSFHosts()
	case "P25":
		parsed = parseSimpleHosts("P25Hosts.txt", "P25")
	case "NXDN":
		parsed = parseSimpleHosts("NXDNHosts.txt", "NXDN")
	case "M17":
		parsed = parseSimpleHosts("M17Hosts.txt", "M17")
	}
	all := make([]ServerEntry, 0, len(parsed)+16)
	seen := map[string]bool{}
	add := func(x ServerEntry) {
		x = decorateServer(x)
		key := strings.ToUpper(x.Kind) + "|" + strings.ToUpper(x.Name) + "|" + strings.ToLower(x.Address)
		if seen[key] {
			return
		}
		seen[key] = true
		all = append(all, x)
	}
	for _, x := range seedCatalog(proto) {
		add(x)
	}
	for _, x := range parsed {
		add(x)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Priority != all[j].Priority {
			return all[i].Priority < all[j].Priority
		}
		if all[i].Kind != all[j].Kind {
			return all[i].Kind < all[j].Kind
		}
		return strings.ToLower(all[i].Name) < strings.ToLower(all[j].Name)
	})
	total = len(all)
	q := strings.ToLower(strings.TrimSpace(query))
	if q != "" {
		filtered := make([]ServerEntry, 0, len(all))
		for _, x := range all {
			blob := strings.ToLower(x.Name + " " + x.ID + " " + x.Address + " " + x.Kind + " " + x.Description)
			if strings.Contains(blob, q) {
				filtered = append(filtered, x)
			}
		}
		items = filtered
	} else {
		items = all
	}
	famSet := map[string]bool{}
	for _, x := range items {
		k := x.Kind
		if k == "" {
			k = proto
		}
		famSet[k] = true
	}
	for k := range famSet {
		families = append(families, k)
	}
	sort.Strings(families)
	return items, total, families
}

type hostSource struct {
	Name     string
	URL      string
	MinLines int
}

var upstreamHostSources = []hostSource{
	{"DMR_Hosts.txt", "https://www.pistar.uk/downloads/DMR_Hosts.txt", 50},
	{"YSFHosts.txt", "https://www.pistar.uk/downloads/YSF_Hosts.txt", 50},
	{"FCSHosts.txt", "https://www.pistar.uk/downloads/FCS_Hosts.txt", 10},
	{"P25Hosts.txt", "https://www.pistar.uk/downloads/P25_Hosts.txt", 10},
	{"NXDNHosts.txt", "https://www.pistar.uk/downloads/NXDN_Hosts.txt", 10},
	{"DPlus_Hosts.txt", "https://www.pistar.uk/downloads/DPlus_Hosts.txt", 10},
	{"DExtra_Hosts.txt", "https://www.pistar.uk/downloads/DExtra_Hosts.txt", 10},
	{"DCS_Hosts.txt", "https://www.pistar.uk/downloads/DCS_Hosts.txt", 10},
	{"XLXHosts.txt", "https://www.pistar.uk/downloads/XLXHosts.txt", 10},
	{"M17Hosts.txt", "https://hostfiles.refcheck.radio/M17Hosts.txt", 10},
	{"RadioID.dat", "https://radioid.net/static/dmrid.dat", 1000},
}

func refreshHostfiles() (okCount, failCount int) {
	okCount, failCount, newIDs := downloadHostfiles()
	// catalogMu is free here: saving the configuration takes cfgMu and then catalogMu, so
	// reading it with catalogMu in hand could stop both forever.
	c := loadConfig()
	var own *Config
	if c.Manual || strings.EqualFold(c.NetworkKind, "DG-ID") { // not in the public list
		own = &c
	}
	_ = writeYSFHostsJSON(own)
	applyDStarManual(c)
	if okCount > 0 {
		// MMDVM-Host reloads the list by itself every 24h; only the very first usable
		// list needs a reload, and only while nobody is talking.
		if changed, usable := buildDisplayIDs(c); changed && !usable {
			go reloadRadioWhenIdle()
		}
	}
	if newIDs {
		go refreshAccessList()
	}
	return okCount, failCount
}

func downloadHostfiles() (okCount, failCount int, newIDs bool) {
	catalogMu.Lock()
	defer catalogMu.Unlock()
	dst := hostsDataDir()
	_ = os.MkdirAll(dst, 0o755)
	client := &http.Client{Timeout: 25 * time.Second}
	for i, src := range upstreamHostSources {
		setHostsSync(func(s *hostsSyncState) { s.Done = i })
		// RadioID serves this file with a one-day cache: do not download it more often.
		if src.Name == "RadioID.dat" && !radioIDNeedsUpdate() {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL, nil)
		if err != nil {
			cancel()
			failCount++
			continue
		}
		req.Header.Set("User-Agent", "PU2PNY-V2")
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			failCount++
			continue
		}
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		resp.Body.Close()
		cancel()
		if rerr != nil || resp.StatusCode != 200 {
			failCount++
			continue
		}
		text := string(body)
		lower := strings.ToLower(text[:minInt(len(text), 512)])
		if strings.Contains(lower, "<html") || strings.Contains(lower, "<!doctype") {
			failCount++
			continue
		}
		nonEmptyLines := 0
		for _, l := range strings.Split(text, "\n") {
			if strings.TrimSpace(l) != "" {
				nonEmptyLines++
			}
		}
		if nonEmptyLines < src.MinLines {
			failCount++
			continue
		}
		if src.Name == "RadioID.dat" {
			body, _ = normalizeRadioIDList(body)
		}
		target := filepath.Join(dst, src.Name)
		tmp := target + ".tmp"
		if os.WriteFile(tmp, body, 0o644) == nil && os.Rename(tmp, target) == nil {
			okCount++
			newIDs = newIDs || src.Name == "RadioID.dat"
		} else {
			_ = os.Remove(tmp)
			failCount++
		}
	}
	if okCount > 0 {
		_ = os.WriteFile(filepath.Join(dst, ".updated"), []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o644)
	}
	syncDStarAudioIntoHosts()
	return okCount, failCount, newIDs
}

type ysfJSONReflector struct {
	Designator  string  `json:"designator"`
	Country     string  `json:"country"`
	Name        string  `json:"name"`
	UseXXPrefix bool    `json:"use_xx_prefix"`
	UserCount   string  `json:"user_count"`
	Description string  `json:"description"`
	Port        int     `json:"port"`
	IPv4        *string `json:"ipv4"`
	IPv6        *string `json:"ipv6"`
}

func splitYSFCountryName(full string) (country, name string, useXX bool) {
	s := strings.ToUpper(strings.TrimSpace(full))
	if idx := strings.IndexByte(s, '-'); idx == 2 && len(s) > 3 {
		cc := s[:2]
		rest := s[3:]
		if cc == "XX" {
			return "XX", rest, true
		}
		return cc, rest, false
	}
	return "BR", nonEmpty(s, "XLX026"), false
}

// canonicalYSFStartup returns the exact <CC>-<NAME> format that YSFReflectors::findByName expects.
func canonicalYSFStartup(serverName string) string {
	s := strings.ToUpper(strings.TrimSpace(serverName))
	if s == "" {
		return "BR-XLX026"
	}
	if strings.HasPrefix(s, "FCS") {
		return s
	}
	cc, nm, useXX := splitYSFCountryName(s)
	if useXX {
		return "XX-" + nm
	}
	return cc + "-" + nm
}

func writeYSFHostsJSON(extra *Config) error {
	catalogMu.Lock()
	defer catalogMu.Unlock()
	return writeYSFHostsJSONLocked(extra)
}

func writeYSFHostsJSONLocked(extra *Config) error {
	dst := hostsDataDir()
	_ = os.MkdirAll(dst, 0o755)
	seen := map[string]bool{}
	refs := make([]ysfJSONReflector, 0, 256)
	addRef := func(id, fullName, desc, addr string, port int) {
		addr = strings.TrimSpace(addr)
		if addr == "" || port <= 0 {
			return
		}
		cc, nm, useXX := splitYSFCountryName(fullName)
		key := cc + "-" + nm
		if seen[key] {
			return
		}
		seen[key] = true
		if id == "" {
			id = "99999"
		}
		if desc == "" {
			desc = nm
		}
		ip := addr
		refs = append(refs, ysfJSONReflector{
			Designator:  id,
			Country:     cc,
			Name:        nm,
			UseXXPrefix: useXX,
			UserCount:   "001",
			Description: desc,
			Port:        port,
			IPv4:        &ip,
			IPv6:        nil,
		})
	}
	// Guarantee currently configured YSF server is always present in YSFHosts.json
	if extra != nil && strings.EqualFold(extra.Protocol, "YSF") && extra.ServerAddress != "" && extra.ServerPort > 0 && !strings.HasPrefix(strings.ToUpper(extra.ServerName), "FCS") {
		addRef("99001", nonEmpty(extra.ServerName, "BR-XLX026"), nonEmpty(extra.ServerName, "Custom YSF"), extra.ServerAddress, extra.ServerPort)
	}
	for _, s := range seedCatalog("YSF") {
		if s.Kind == "YSF" {
			addRef(s.ID, s.Name, s.Description, s.Address, s.Port)
		}
	}
	for _, s := range parseYSFHosts() {
		if s.Kind == "YSF" {
			addRef(s.ID, s.Name, s.Description, s.Address, s.Port)
		}
	}
	payload := map[string]any{"reflectors": refs}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	target := filepath.Join(dst, "YSFHosts.json")
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

// syncDStarAudioIntoHosts ensures DStarGateway's [Paths] data= directory has all upstream
// voice/time AMBE+INDX files alongside hostfiles so connection & hourly announcements work.
func syncDStarAudioIntoHosts() {
	srcDir := timeAudioDir
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return
	}
	dst := hostsDataDir()
	_ = os.MkdirAll(dst, 0o755)
	pt := voiceLang() == "pt_PT"
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		// dstargateway has no Portuguese in its list and falls back to en_GB, although the
		// recordings exist: they are delivered under that name.
		src := e.Name()
		if pt && strings.HasPrefix(src, "en_GB.") {
			src = "pt_PT" + strings.TrimPrefix(src, "en_GB")
		}
		b, err := os.ReadFile(filepath.Join(srcDir, src))
		if err != nil {
			continue
		}
		target := filepath.Join(dst, e.Name())
		if old, err := os.ReadFile(target); err != nil || !bytes.Equal(old, b) {
			_ = os.WriteFile(target, b, 0o644)
		}
	}
}

func hostsLastSync() string {
	return strings.TrimSpace(readFile(filepath.Join(hostsDataDir(), ".updated")))
}

// startAutoHostSync updates all reflector hostlists + DMRIds.dat contacts automatically
// on boot (once Internet is up) and every 12 hours thereafter.
func startAutoHostSync() {
	// Wait up to 2 minutes for Internet after boot
	for i := 0; i < 24; i++ {
		if internetUp() {
			break
		}
		time.Sleep(5 * time.Second)
	}
	if internetUp() {
		syncHostsAndWait()
	}
	t := time.NewTicker(12 * time.Hour)
	defer t.Stop()
	for range t.C {
		if internetUp() {
			syncHostsAndWait()
		}
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func serversHandler(w http.ResponseWriter, r *http.Request) {
	ensureHostsSeeded()
	proto := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(r.URL.Query().Get("protocol")), "-", ""))
	if proto == "" {
		proto = "DMR"
	}
	query := r.URL.Query().Get("q")
	refreshed := false
	okCount, failCount := 0, 0
	if r.Method == http.MethodPost {
		if !requireOrigin(w, r) {
			return
		}
		if r.URL.Query().Get("async") != "" {
			syncHostsOnce(true)
			writeJSON(w, 202, map[string]any{"ok": true, "hosts_sync": hostsSyncStatus()})
			return
		}
		okCount, failCount = refreshHostfiles()
		refreshed = true
	} else if r.Method != http.MethodGet {
		http.Error(w, "GET or POST", http.StatusMethodNotAllowed)
		return
	}
	items, total, families := buildCatalog(proto, query)
	_, updatedErr := os.Stat(filepath.Join(hostsDataDir(), ".updated"))
	resp := map[string]any{
		"ok":            true,
		"protocol":      proto,
		"servers":       items,
		"total":         total,
		"matched":       len(items),
		"families":      families,
		"cache_updated": updatedErr == nil,
		"hosts_sync":    hostsSyncStatus(),
	}
	if refreshed {
		resp["refreshed"] = true
		resp["updated_files"] = okCount
		resp["failed_files"] = failCount
		if okCount > 0 {
			resp["message"] = fmt.Sprintf("Listas públicas atualizadas (%d arquivo(s)). %d servidores disponíveis para %s.", okCount, total, proto)
		} else {
			resp["message"] = fmt.Sprintf("Sem acesso às listas remotas agora; usando catálogo local (%d servidores para %s).", total, proto)
		}
	}
	writeJSON(w, 200, resp)
}

func gatewayProcessForProtocol(proto, networkKind string) string {
	switch strings.ToUpper(proto) {
	case "DMR":
		return "DMRGateway"
	case "DSTAR":
		return "dstargateway"
	case "YSF":
		if strings.EqualFold(networkKind, "DG-ID") {
			return "DGIdGateway"
		}
		return "YSFGateway"
	case "P25":
		return "P25Gateway"
	case "NXDN":
		return "NXDNGateway"
	case "POCSAG":
		return "DAPNETGateway"
	case "M17":
		return "M17Gateway"
	case "FM":
		return "FMGateway"
	}
	return ""
}

func protocolStatusHandler(w http.ResponseWriter, r *http.Request) {
	c := loadConfig()
	gw := gatewayProcessForProtocol(c.Protocol, c.NetworkKind)
	hostUp := procAlive("MMDVM-Host")
	gwUp := gw != "" && procAlive(gw)
	conn := connectivityV3()
	netUp, _ := conn["internet"].(bool)
	active := hostUp && (gw == "" || gwUp)
	link := linkSnapshot(c, netUp)
	// Only what the gateway confirmed counts as connected. "running" means the gateway is
	// up but does not say whether the server accepted.
	connected := link["state"] == linkConnected && link["reason"] != "direct"
	state := "idle"
	msg := "Aguardando configuração de protocolo."
	if c.Protocol != "" && c.RXHz > 0 {
		if connected {
			state = "connected"
			msg = fmt.Sprintf("%s ativo em %s.", c.Protocol, nonEmpty(c.ServerName, c.ServerAddress))
		} else if link["state"] == linkRunning {
			state = "running"
			msg = "Rádio ligado. Este modo não informa se o servidor aceitou a conexão."
		} else if active {
			state = "active"
			msg = "Rádio ligado; aguardando o servidor responder."
		} else if hostUp || gwUp {
			state = "starting"
			msg = "Serviços de rádio inicializando..."
		} else {
			state = "stopped"
			msg = "Perfil salvo; serviços de rádio parados ou aguardando ativação."
		}
	}
	writeJSON(w, 200, map[string]any{
		"ok":             true,
		"protocol":       c.Protocol,
		"kind":           c.NetworkKind,
		"server_name":    c.ServerName,
		"address":        c.ServerAddress,
		"port":           c.ServerPort,
		"module":         c.Module,
		"local_module":   nonEmpty(c.DStarLocalMod, "B"),
		"gateway":        gw,
		"host_active":    hostUp,
		"gateway_active": gwUp,
		"active":         active,
		"connected":      connected,
		"link":           link,
		"state":          state,
		"message":        msg,
	})
}

func berCalibrationHandler(w http.ResponseWriter, r *http.Request) {
	c := loadConfig()
	if r.Method == http.MethodGet {
		snap := liveSnapshot()
		var berVal, rssiVal any
		if act, ok := snap["active"].(map[string]any); ok {
			berVal = act["ber"]
			rssiVal = act["rssi"]
		}
		writeJSON(w, 200, map[string]any{
			"ok":               true,
			"saved_rx_offset_hz": c.RXOffset,
			"rx_offset_hz":     c.RXOffset,
			"ber":              berVal,
			"rssi":             rssiVal,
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
		Action     string `json:"action"`
		RXOffsetHz int    `json:"rx_offset_hz"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "pedido inválido"})
		return
	}
	if in.RXOffsetHz < -10000 || in.RXOffsetHz > 10000 {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "RXOffset fora da faixa permitida (-10000 a 10000 Hz)"})
		return
	}
	c.RXOffset = in.RXOffsetHz
	if err := saveConfig(c); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao aplicar RXOffset"})
		return
	}
	go restartRadio()
	writeJSON(w, 200, map[string]any{
		"ok":           true,
		"rx_offset_hz": c.RXOffset,
		"message":      fmt.Sprintf("RXOffset %d Hz aplicado ao MMDVM-Host.", c.RXOffset),
	})
}
