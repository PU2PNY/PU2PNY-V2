package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Servers typed by the operator. The gateways of XLX, D-Star, C4FM, P25, NXDN and M17 only
// know servers by name, from a list. A typed one goes first in the list each of them reads,
// so the address and port of the operator are the ones really used.

var (
	manualHostRx = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.\-]{0,58}[A-Za-z0-9])?$`)
	manualNameRx = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._+/\-]{0,39}$`)
	manualRules  = map[string]struct {
		rx  *regexp.Regexp
		why string
	}{
		"XLX":   {regexp.MustCompile(`^XLX[A-Z0-9]{3}$`), "escreva o refletor como XLX e 3 números ou letras (ex.: XLX026)"},
		"DSTAR": {regexp.MustCompile(`^(XLX|XRF|REF|DCS)[A-Z0-9]{3}$`), "escreva o refletor como XLX, XRF, REF ou DCS e 3 números ou letras (ex.: DCS018)"},
		"FCS":   {regexp.MustCompile(`^FCS[0-9]{5}$`), "escreva a sala FCS com 5 números (ex.: FCS00112)"},
		"YSF":   {regexp.MustCompile(`^[A-Z0-9][A-Z0-9 ._+/\-]{0,12}$|^[A-Z]{2}-[A-Z0-9][A-Z0-9 ._+/\-]{0,12}$`), "o nome do refletor pode ter até 16 letras (ex.: BR-XLX026)"},
		"M17":   {regexp.MustCompile(`^[A-Z0-9\-]{3,7}$`), "escreva o refletor M17 com até 7 letras (ex.: M17-BRA)"},
	}
)

const manualMark = "#PU2PNY-MANUAL"

func isXLX(kind, name string) bool {
	return strings.EqualFold(kind, "XLX") || strings.HasPrefix(strings.ToUpper(strings.TrimSpace(name)), "XLX")
}

// checkManual validates and completes what was typed.
func checkManual(proto string, p *ProtocolProfile) error {
	p.ServerName, p.ServerAddress = strings.TrimSpace(p.ServerName), strings.TrimSpace(p.ServerAddress)
	kind := strings.ToUpper(p.NetworkKind)
	rule := ""
	switch {
	case proto == "DMR" && isXLX(kind, p.ServerName):
		rule, p.NetworkKind = "XLX", "XLX"
	case proto == "DSTAR", proto == "M17":
		rule = proto
	case proto == "YSF" && kind == "FCS":
		rule = "FCS"
	case proto == "YSF":
		rule = "YSF"
	}
	if rule != "" {
		p.ServerName = strings.ToUpper(p.ServerName)
		if r := manualRules[rule]; !r.rx.MatchString(p.ServerName) {
			return errors.New(r.why)
		}
	} else if !manualNameRx.MatchString(p.ServerName) {
		return errors.New("escreva um nome para o servidor, sem acentos, com até 40 letras")
	}
	switch rule {
	case "DSTAR": // the kind of the reflector decides the port
		k := map[string]struct {
			kind string
			port int
		}{"REF": {"DPlus", 20001}, "XRF": {"DExtra", 30001}, "DCS": {"DCS", 30051}, "XLX": {"XLX", 30051}}[p.ServerName[:3]]
		p.NetworkKind, p.ServerPort = k.kind, k.port
	case "FCS": // the gateway finds the address by the name of the room
		p.ServerAddress, p.ServerPort = strings.ToLower(p.ServerName[:6])+".xreflector.net", 62500
	}
	if proto == "P25" || proto == "NXDN" {
		if n, err := strconv.Atoi(digitsRx.FindString(p.ServerName)); err != nil || n < 1 || n > 65535 {
			return errors.New("escreva o número (TG) do refletor, de 1 a 65535")
		}
	}
	if !manualHostRx.MatchString(p.ServerAddress) {
		return errors.New("endereço do servidor inválido: use um nome ou IP, sem http e sem espaços")
	}
	if p.ServerPort < 1 || p.ServerPort > 65535 {
		return errors.New("informe uma porta válida (1 a 65535)")
	}
	return nil
}

// xlxHosts answers the list and the number that DMRGateway has to use for an XLX.
func xlxHosts(manual bool, name, addr string) (file, id string) {
	file, id = filepath.Join(hostsDataDir(), "XLXHosts.txt"), xlxStartupFromName(name)
	name = strings.ToUpper(strings.TrimSpace(name))
	if !manual || !manualRules["XLX"].rx.MatchString(name) || !manualHostRx.MatchString(addr) {
		return file, id
	}
	id = name[3:]
	own := filepath.Join(mmdvmDir, "XLXHosts.txt")
	if os.WriteFile(own, []byte(id+";"+addr+";4001\n"+readHostFileText("XLXHosts.txt")), 0o644) != nil {
		return file, xlxStartupFromName(name)
	}
	return own, id
}

// digitalHosts writes the list that P25Gateway and NXDNGateway need: they refuse to start
// without one in JSON. It has the chosen server; the public list comes after it.
func digitalHosts(file string, c Config) string {
	target := filepath.Join(mmdvmDir, file)
	list := []map[string]any{}
	if tg, err := strconv.Atoi(digitsRx.FindString(c.ServerName)); err == nil && c.ServerAddress != "" && c.ServerPort > 0 {
		list = append(list, map[string]any{"designator": tg, "port": c.ServerPort, "ipv4": c.ServerAddress, "ipv6": nil})
	}
	b, _ := json.Marshal(map[string]any{"reflectors": list})
	_ = os.WriteFile(target, b, 0o644)
	return target
}

// m17Hosts puts the typed server in a list of its own, read before the public one.
func m17Hosts(c Config) (first, second string) {
	public := filepath.Join(hostsDataDir(), "M17Hosts.txt")
	if !c.Manual {
		return public, ""
	}
	own := filepath.Join(mmdvmDir, "M17Hosts.txt")
	if os.WriteFile(own, []byte(strings.ToUpper(c.ServerName)+" "+c.ServerAddress+" "+strconv.Itoa(c.ServerPort)+"\n"), 0o644) != nil {
		return public, ""
	}
	return own, public
}

// applyDStarManual writes the typed reflector in the list of its kind, locked, so that no
// other source changes its address. It runs again after the public lists are downloaded.
func applyDStarManual(c Config) {
	catalogMu.Lock()
	defer catalogMu.Unlock()
	want := ""
	if c.Manual && c.Protocol == "DSTAR" && manualRules["DSTAR"].rx.MatchString(c.ServerName) && manualHostRx.MatchString(c.ServerAddress) {
		want = map[string]string{"REF": "DPlus_Hosts.txt", "XRF": "DExtra_Hosts.txt"}[c.ServerName[:3]]
		if want == "" {
			want = "DCS_Hosts.txt"
		}
	}
	for _, name := range []string{"DPlus_Hosts.txt", "DExtra_Hosts.txt", "DCS_Hosts.txt"} {
		path := filepath.Join(hostsDataDir(), name)
		old := readFile(path)
		text := old
		if strings.HasPrefix(text, manualMark+"\n") { // the mark and one line
			if parts := strings.SplitN(text, "\n", 3); len(parts) == 3 {
				text = parts[2]
			}
		}
		if name == want {
			text = manualMark + "\n" + c.ServerName + " " + c.ServerAddress + " L\n" + text
		}
		if text != old {
			tmp := path + ".tmp"
			if os.WriteFile(tmp, []byte(text), 0o644) == nil {
				_ = os.Rename(tmp, path)
			}
		}
	}
}
