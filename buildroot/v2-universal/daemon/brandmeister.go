package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// BrandMeister uses two different secrets. The Hotspot Security password connects the
// hotspot and lives in the DMR profile. The API key, kept here, only controls the
// talkgroups of a hotspot that is already connected (API 2.1, api.brandmeister.network/docs).

var bmAPI = "https://api.brandmeister.network/v2"

const bmKeyFile = "brandmeister-api.json"

var (
	bmKeyRx  = regexp.MustCompile(`^[A-Za-z0-9._~+/=\-]+$`)
	bmClient = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
)

func bmKey() string {
	var s struct {
		Key string `json:"key"`
	}
	_ = json.Unmarshal([]byte(readFile(setupStatePath(bmKeyFile))), &s)
	return s.Key
}

// bmDevice is the number this hotspot uses on BrandMeister, as written for DMRGateway: it
// already has the ESSID. Empty when BrandMeister is not in use.
func bmDevice(c Config) string {
	if c.Protocol != "DMR" {
		return ""
	}
	id, addr, on := "", "", false
	for _, raw := range append(strings.Split(readFile(filepath.Join(mmdvmDir, "DMRGateway.ini")), "\n"), "[end]") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "[") {
			if on && id != "" && ownKeyNetwork("", addr) == "BrandMeister" {
				return id
			}
			id, addr, on = "", "", false
			continue
		}
		k, v, _ := strings.Cut(line, "=")
		switch k {
		case "Id":
			id = v
		case "Address":
			addr = v
		case "Enabled":
			on = v == "1"
		}
	}
	return ""
}

func bmCall(ctx context.Context, method, path string, in any) ([]byte, error) {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, bmAPI+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "PU2PNY-V2/"+currentVersion())
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if !strings.HasSuffix(path, "/profile") { // the list is public
		req.Header.Set("Authorization", "Bearer "+bmKey())
	}
	resp, err := bmClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("A BrandMeister não respondeu. Tente de novo em alguns minutos.")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		return nil, fmt.Errorf("A BrandMeister recusou a chave de API. Confira se ela foi copiada inteira e se é da conta dona deste ID.")
	case resp.StatusCode == 404:
		return nil, fmt.Errorf("A BrandMeister ainda não conhece este hotspot. Conecte primeiro e espere alguns minutos.")
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return nil, fmt.Errorf("A BrandMeister não aceitou o pedido. Tente de novo em alguns minutos.")
	}
	return b, nil
}

type bmTG struct {
	TG   int `json:"talkgroup"`
	Slot int `json:"slot"`
}

// bmGroups accepts a list or an object of subscriptions: the service documents both forms.
func bmGroups(raw json.RawMessage) []bmTG {
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		var m map[string]json.RawMessage
		_ = json.Unmarshal(raw, &m)
		for _, v := range m {
			items = append(items, v)
		}
	}
	out := []bmTG{}
	for _, it := range items {
		var x struct {
			TG   json.Number `json:"talkgroup"`
			Slot json.Number `json:"slot"`
		}
		if json.Unmarshal(it, &x) != nil {
			continue
		}
		tg, _ := x.TG.Int64()
		slot, _ := x.Slot.Int64()
		if tg > 0 {
			out = append(out, bmTG{int(tg), int(slot)})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Slot < out[j].Slot || out[i].Slot == out[j].Slot && out[i].TG < out[j].TG
	})
	return out
}

func brandmeisterHandler(w http.ResponseWriter, r *http.Request) {
	c := loadConfig()
	id, duplex := bmDevice(c), effectiveDuplex(c)
	fail := func(code int, msg string) { writeJSON(w, code, map[string]any{"ok": false, "error": msg}) }
	reply := func(msg string) {
		m := map[string]any{"ok": true, "key_set": bmKey() != "", "device": id, "duplex": duplex, "message": msg, "static": []bmTG{}, "dynamic": []bmTG{}}
		if id != "" {
			var p map[string]json.RawMessage
			b, err := bmCall(r.Context(), "GET", "/device/"+id+"/profile", nil)
			if err != nil {
				m["warning"] = err.Error()
			} else if json.Unmarshal(b, &p) == nil {
				m["static"], m["dynamic"] = bmGroups(p["staticSubscriptions"]), bmGroups(p["dynamicSubscriptions"])
			}
		}
		writeJSON(w, 200, m)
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
		Action string `json:"action"`
		Key    string `json:"key"`
		TG     int    `json:"tg"`
		Slot   int    `json:"slot"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in) != nil {
		fail(400, "pedido inválido")
		return
	}
	switch in.Action {
	case "key":
		key := strings.Join(strings.Fields(in.Key), "") // copied in several lines
		if key != "" && (len(key) < 40 || len(key) > 4096 || !bmKeyRx.MatchString(key)) {
			fail(400, "Isto não parece uma chave de API da BrandMeister. Copie a chave inteira.")
			return
		}
		b, _ := json.Marshal(map[string]string{"key": key})
		if writeSetupState(bmKeyFile, b) != nil {
			fail(500, "Não foi possível guardar a chave no cartão.")
			return
		}
		if key == "" {
			reply("Chave de API apagada.")
		} else {
			reply("Chave de API salva.")
		}
		return
	case "add", "remove", "drop-call", "drop-dynamic":
	default:
		fail(400, "ação desconhecida")
		return
	}
	if bmKey() == "" {
		fail(400, "Salve antes a chave de API da BrandMeister.")
		return
	}
	if id == "" {
		fail(409, "Conecte antes o hotspot na BrandMeister.")
		return
	}
	// BrandMeister sees a simplex hotspot always on slot 0.
	if !duplex {
		in.Slot = 0
	} else if in.Slot != 1 && in.Slot != 2 {
		fail(400, "Escolha o Slot 1 ou o Slot 2.")
		return
	}
	if (in.Action == "add" || in.Action == "remove") && (in.TG < 1 || in.TG > 16777215) {
		fail(400, "Digite o número do TG.")
		return
	}
	var err error
	done := ""
	switch in.Action {
	case "add":
		_, err = bmCall(r.Context(), "POST", "/device/"+id+"/talkgroup", map[string]int{"slot": in.Slot, "group": in.TG})
		done = fmt.Sprintf("TG %d fixado.", in.TG)
	case "remove":
		_, err = bmCall(r.Context(), "DELETE", fmt.Sprintf("/device/%s/talkgroup/%d/%d", id, in.Slot, in.TG), nil)
		done = fmt.Sprintf("TG %d retirado.", in.TG)
	case "drop-call":
		_, err = bmCall(r.Context(), "GET", fmt.Sprintf("/device/%s/action/dropCallRoute/%d", id, in.Slot), nil)
		done = "Chamada derrubada."
	case "drop-dynamic":
		_, err = bmCall(r.Context(), "GET", fmt.Sprintf("/device/%s/action/dropDynamicGroups/%d", id, in.Slot), nil)
		done = "TGs temporários retirados."
	}
	if err != nil {
		fail(502, err.Error())
		return
	}
	reply(done)
}
