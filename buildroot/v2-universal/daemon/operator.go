package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Native Go operator lookup (RadioID + QRZ photo/profile with 7-day disk cache)
// and Expert interactive web terminal for PU2PNY-V2 Universal.

type OperatorProfile struct {
	Callsign    string `json:"callsign"`
	ID          string `json:"id,omitempty"`
	Name        string `json:"name,omitempty"`
	City        string `json:"city,omitempty"`
	State       string `json:"state,omitempty"`
	Country     string `json:"country,omitempty"`
	CountryCode string `json:"country_code,omitempty"`
	PhotoURL    string `json:"photo_url,omitempty"`
	Updated     string `json:"updated,omitempty"`
}

var (
	photoCacheDir = envOr("PU2PNY_PHOTO_CACHE_DIR", "/var/cache/pu2pny/photos")
	opCacheMu     sync.Mutex
	opCache       = map[string]*OperatorProfile{}
	opInFlight    = map[string]bool{}
	opCallRx      = regexp.MustCompile(`^[A-Z0-9]{3,12}(?:/[A-Z0-9]{1,6})?$`)
	opIDRx        = regexp.MustCompile(`^[0-9]{5,9}$`)
	ogImageRx1    = regexp.MustCompile(`(?i)<meta[^>]+property=["']og:image["'][^>]+content=["']([^"']+)["']`)
	ogImageRx2    = regexp.MustCompile(`(?i)<meta[^>]+content=["']([^"']+)["'][^>]+property=["']og:image["']`)
)

var countryCodeMap = map[string]string{
	"brazil": "BR", "brasil": "BR", "united states": "US", "usa": "US",
	"united kingdom": "GB", "england": "GB", "portugal": "PT", "spain": "ES",
	"france": "FR", "germany": "DE", "italy": "IT", "argentina": "AR",
	"uruguay": "UY", "paraguay": "PY", "chile": "CL", "bolivia": "BO",
	"peru": "PE", "colombia": "CO", "mexico": "MX", "canada": "CA",
	"japan": "JP", "australia": "AU", "new zealand": "NZ", "netherlands": "NL",
	"belgium": "BE", "switzerland": "CH", "austria": "AT", "poland": "PL",
	"norway": "NO", "sweden": "SE", "denmark": "DK", "finland": "FI",
	"ireland": "IE", "south africa": "ZA",
}

func operatorPhotoPath(call string) string {
	safe := strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(call)), "/", "_")
	return filepath.Join(photoCacheDir, safe+".img")
}

func qrzCredsPath() string {
	return filepath.Join(setupDataDir, "qrz.json")
}

func formatAnyID(v any) string {
	switch t := v.(type) {
	case float64:
		if t <= 0 {
			return ""
		}
		return strconv.FormatInt(int64(t), 10)
	case int:
		if t <= 0 {
			return ""
		}
		return strconv.Itoa(t)
	case int64:
		if t <= 0 {
			return ""
		}
		return strconv.FormatInt(t, 10)
	case string:
		s := strings.TrimSpace(t)
		if s == "" || s == "0" {
			return ""
		}
		return s
	}
	return ""
}

var (
	localDMRMu     sync.Mutex
	localDMRByID   map[string]string
	localDMRLoaded time.Time
)

func invalidateLocalDMRCache() {
	localDMRMu.Lock()
	localDMRByID = nil
	localDMRLoaded = time.Time{}
	localDMRMu.Unlock()
}

func lookupLocalDMRCall(dmrID string) string {
	dmrID = strings.TrimSpace(dmrID)
	if !opIDRx.MatchString(dmrID) {
		return ""
	}
	localDMRMu.Lock()
	defer localDMRMu.Unlock()
	if localDMRByID == nil || time.Since(localDMRLoaded) > 10*time.Minute {
		p := filepath.Join(hostsDataDir(), "DMRIds.dat")
		if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
			m := make(map[string]string, 4096)
			for _, line := range strings.Split(string(b), "\n") {
				f := strings.Fields(line)
				if len(f) >= 2 && opIDRx.MatchString(f[0]) {
					m[f[0]] = strings.ToUpper(f[1])
				}
			}
			localDMRByID = m
			localDMRLoaded = time.Now()
		}
	}
	if localDMRByID != nil {
		return localDMRByID[dmrID]
	}
	return ""
}

func httpFetchLimited(ctx context.Context, rawURL string, form url.Values, limit int64) ([]byte, error) {
	var body io.Reader
	method := http.MethodGet
	if form != nil {
		method = http.MethodPost
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux armv7l) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

var (
	qrzMyPicRx  = regexp.MustCompile(`(?i)<img[^>]+id=["']mypic["'][^>]+src=["']([^"']+)["']`)
	hamqthPicRx = regexp.MustCompile(`(?i)https://(?:www\.)?hamqth\.com/images/[^"' <>]+\.(?:jpg|jpeg|png|webp)`)
	qrzcqPicRx  = regexp.MustCompile(`(?i)https://(?:www\.|cdn\.)?qrzcq\.(?:com|net)/img/(?:call|user|avatar)[^"' <>]+\.(?:jpg|jpeg|png|webp)`)
)

func fetchQRZPhoto(ctx context.Context, call string) string {
	call = strings.ToUpper(strings.TrimSpace(call))
	if !opCallRx.MatchString(call) {
		return ""
	}
	dest := operatorPhotoPath(call)
	if st, err := os.Stat(dest); err == nil && time.Since(st.ModTime()) < 7*24*time.Hour && st.Size() > 64 {
		return "/api/operator/photo/" + filepath.Base(dest)
	}

	imgURL := ""
	// 1. Optional QRZ XML API credentials (official QRZ API — works reliably even behind Cloudflare)
	if b, err := os.ReadFile(qrzCredsPath()); err == nil {
		var creds struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if json.Unmarshal(b, &creds) == nil && creds.Username != "" && creds.Password != "" {
			if raw, err := httpFetchLimited(ctx, "https://xmldata.qrz.com/xml/current/", url.Values{
				"username": {creds.Username},
				"password": {creds.Password},
				"agent":    {"PU2PNY-V2"},
			}, 256*1024); err == nil {
				var auth struct {
					Session struct {
						Key string `xml:"Key"`
					} `xml:"Session"`
				}
				if xml.Unmarshal(raw, &auth) == nil && auth.Session.Key != "" {
					if raw2, err := httpFetchLimited(ctx, "https://xmldata.qrz.com/xml/current/", url.Values{
						"s":        {auth.Session.Key},
						"callsign": {call},
					}, 256*1024); err == nil {
						var bio struct {
							Callsign struct {
								Image string `xml:"image"`
							} `xml:"Callsign"`
						}
						if xml.Unmarshal(raw2, &bio) == nil && bio.Callsign.Image != "" {
							imgURL = strings.TrimSpace(bio.Callsign.Image)
						}
					}
				}
			}
		}
	}

	// 2. Public QRZ bio page fallback (when accessible)
	if imgURL == "" {
		if page, err := httpFetchLimited(ctx, "https://www.qrz.com/db/"+url.PathEscape(call), nil, 768*1024); err == nil {
			s := string(page)
			if m := qrzMyPicRx.FindStringSubmatch(s); m != nil {
				imgURL = m[1]
			} else if m := ogImageRx1.FindStringSubmatch(s); m != nil {
				imgURL = m[1]
			} else if m := ogImageRx2.FindStringSubmatch(s); m != nil {
				imgURL = m[1]
			}
		}
	}

	// 3. Public HamQTH / QRZCQ operator photo fallback (no login required)
	if imgURL == "" {
		if page, err := httpFetchLimited(ctx, "https://www.hamqth.com/"+url.PathEscape(call), nil, 512*1024); err == nil {
			if m := hamqthPicRx.FindString(string(page)); m != "" {
				imgURL = m
			}
		}
	}
	if imgURL == "" {
		if page, err := httpFetchLimited(ctx, "https://www.qrzcq.com/call/"+url.PathEscape(call), nil, 512*1024); err == nil {
			if m := qrzcqPicRx.FindString(string(page)); m != "" {
				imgURL = m
			}
		}
	}

	if imgURL == "" {
		return ""
	}
	u, err := url.Parse(imgURL)
	if err != nil || u.Scheme != "https" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	allowed := host == "cdn-bio.qrz.com" || host == "files.qrz.com" ||
		host == "www.hamqth.com" || host == "hamqth.com" ||
		host == "www.qrzcq.com" || host == "cdn.qrzcq.net" ||
		(host == "s3.amazonaws.com" && strings.HasPrefix(u.Path, "/files.qrz.com/"))
	if !allowed {
		return ""
	}
	imgBytes, err := httpFetchLimited(ctx, imgURL, nil, 2<<20)
	if err != nil || len(imgBytes) < 16 {
		return ""
	}
	isJPEG := len(imgBytes) >= 3 && imgBytes[0] == 0xFF && imgBytes[1] == 0xD8 && imgBytes[2] == 0xFF
	isPNG := len(imgBytes) >= 4 && imgBytes[0] == 0x89 && imgBytes[1] == 'P' && imgBytes[2] == 'N' && imgBytes[3] == 'G'
	isWEBP := len(imgBytes) >= 4 && string(imgBytes[:4]) == "RIFF"
	if !isJPEG && !isPNG && !isWEBP {
		return ""
	}
	if err := os.MkdirAll(photoCacheDir, 0o755); err != nil {
		return ""
	}
	tmp := dest + ".tmp"
	if os.WriteFile(tmp, imgBytes, 0o644) == nil && os.Rename(tmp, dest) == nil {
		return "/api/operator/photo/" + filepath.Base(dest)
	}
	_ = os.Remove(tmp)
	return ""
}

func lookupOperator(ctx context.Context, key string) *OperatorProfile {
	key = strings.ToUpper(strings.TrimSpace(key))
	if key == "" || (!opCallRx.MatchString(key) && !opIDRx.MatchString(key)) {
		return nil
	}
	opCacheMu.Lock()
	if cached, ok := opCache[key]; ok {
		cp := *cached
		opCacheMu.Unlock()
		return &cp
	}
	opCacheMu.Unlock()

	prof := &OperatorProfile{Updated: time.Now().UTC().Format(time.RFC3339)}
	if opIDRx.MatchString(key) {
		prof.ID = key
		if localCall := lookupLocalDMRCall(key); localCall != "" {
			prof.Callsign = localCall
		}
	} else {
		prof.Callsign = key
	}

	field := "callsign"
	if opIDRx.MatchString(key) {
		field = "id"
	}
	apiURL := "https://radioid.net/api/dmr/user/?" + field + "=" + url.QueryEscape(key)
	if raw, err := httpFetchLimited(ctx, apiURL, nil, 512*1024); err == nil {
		var res struct {
			Results []struct {
				ID          any    `json:"id"`
				Callsign    string `json:"callsign"`
				FName       string `json:"fname"`
				Surname     string `json:"surname"`
				Name        string `json:"name"`
				City        string `json:"city"`
				State       string `json:"state"`
				Country     string `json:"country"`
				CountryCode string `json:"country_code"`
			} `json:"results"`
		}
		if json.Unmarshal(raw, &res) == nil && len(res.Results) > 0 {
			r := res.Results[0]
			for _, cand := range res.Results {
				if strings.EqualFold(cand.Callsign, key) || formatAnyID(cand.ID) == key {
					r = cand
					break
				}
			}
			if r.Callsign != "" {
				prof.Callsign = strings.ToUpper(strings.TrimSpace(r.Callsign))
			}
			if idStr := formatAnyID(r.ID); idStr != "" {
				prof.ID = idStr
			}
			fullName := strings.TrimSpace(strings.TrimSpace(r.FName) + " " + strings.TrimSpace(r.Surname))
			if fullName == "" {
				fullName = strings.TrimSpace(r.Name)
			}
			prof.Name = fullName
			prof.City = strings.TrimSpace(r.City)
			prof.State = strings.TrimSpace(r.State)
			prof.Country = strings.TrimSpace(r.Country)
			cc := strings.ToUpper(strings.TrimSpace(r.CountryCode))
			if len(cc) != 2 {
				cc = countryCodeMap[strings.ToLower(prof.Country)]
			}
			prof.CountryCode = cc
		}
	}

	if prof.Callsign != "" {
		prof.PhotoURL = fetchQRZPhoto(ctx, prof.Callsign)
	}

	opCacheMu.Lock()
	if len(opCache) > 500 {
		opCache = map[string]*OperatorProfile{}
	}
	opCache[key] = prof
	if prof.Callsign != "" {
		opCache[prof.Callsign] = prof
	}
	if prof.ID != "" {
		opCache[prof.ID] = prof
	}
	opCacheMu.Unlock()
	cp := *prof
	return &cp
}

func getCachedOperator(key string) *OperatorProfile {
	key = strings.ToUpper(strings.TrimSpace(key))
	if key == "" {
		return nil
	}
	opCacheMu.Lock()
	if p, ok := opCache[key]; ok {
		cp := *p
		opCacheMu.Unlock()
		return &cp
	}
	if !opInFlight[key] {
		opInFlight[key] = true
		go func(k string) {
			defer func() {
				opCacheMu.Lock()
				delete(opInFlight, k)
				opCacheMu.Unlock()
			}()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if prof := lookupOperator(ctx, k); prof != nil {
				broadcastLiveSSE()
			}
		}(key)
	}
	opCacheMu.Unlock()
	return nil
}

func operatorLookupHandler(w http.ResponseWriter, r *http.Request) {
	q := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("q")))
	if q == "" {
		q = strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("callsign")))
	}
	if q == "" {
		q = loadConfig().Callsign
	}
	if q == "" {
		writeJSON(w, 200, map[string]any{"ok": true, "operator": nil})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	prof := lookupOperator(ctx, q)
	writeJSON(w, 200, map[string]any{"ok": true, "operator": prof})
}

func operatorPhotoUploadHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "imagem inválida (máximo 2 MB)"})
		return
	}
	call := strings.ToUpper(strings.TrimSpace(r.FormValue("callsign")))
	if call == "" {
		call = strings.ToUpper(strings.TrimSpace(loadConfig().Callsign))
	}
	if !opCallRx.MatchString(call) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "indicativo inválido"})
		return
	}
	f, _, err := r.FormFile("photo")
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "selecione uma imagem JPG, PNG ou WEBP"})
		return
	}
	defer f.Close()
	imgBytes, err := io.ReadAll(io.LimitReader(f, 2<<20))
	if err != nil || len(imgBytes) < 16 {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "arquivo vazio ou inválido"})
		return
	}
	isJPEG := len(imgBytes) >= 3 && imgBytes[0] == 0xFF && imgBytes[1] == 0xD8 && imgBytes[2] == 0xFF
	isPNG := len(imgBytes) >= 4 && imgBytes[0] == 0x89 && imgBytes[1] == 'P' && imgBytes[2] == 'N' && imgBytes[3] == 'G'
	isWEBP := len(imgBytes) >= 4 && string(imgBytes[:4]) == "RIFF"
	if !isJPEG && !isPNG && !isWEBP {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "formato não suportado (use JPG, PNG ou WEBP)"})
		return
	}
	if err := os.MkdirAll(photoCacheDir, 0o755); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao criar diretório de fotos"})
		return
	}
	dest := operatorPhotoPath(call)
	if err := os.WriteFile(dest, imgBytes, 0o644); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao gravar foto"})
		return
	}
	photoURL := "/api/operator/photo/" + filepath.Base(dest) + "?v=" + strconv.FormatInt(time.Now().Unix(), 10)
	opCacheMu.Lock()
	if p, ok := opCache[call]; ok {
		p.PhotoURL = photoURL
	} else {
		delete(opCache, call)
	}
	opCacheMu.Unlock()
	broadcastLiveSSE()
	writeJSON(w, 200, map[string]any{"ok": true, "callsign": call, "photo_url": photoURL, "message": "Foto salva para " + call + "."})
}

func operatorPhotoHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/operator/photo/upload" {
		operatorPhotoUploadHandler(w, r)
		return
	}
	name := filepath.Base(strings.TrimPrefix(r.URL.Path, "/api/operator/photo/"))
	if name == "" || name == "." || name == "/" || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	if !strings.HasSuffix(name, ".img") {
		name += ".img"
	}
	full := filepath.Join(photoCacheDir, name)
	data, err := os.ReadFile(full)
	if err != nil || len(data) < 16 {
		http.NotFound(w, r)
		return
	}
	ct := http.DetectContentType(data)
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func qrzCredsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		configured := false
		user := ""
		if b, err := os.ReadFile(qrzCredsPath()); err == nil {
			var c struct {
				Username string `json:"username"`
				Password string `json:"password"`
			}
			if json.Unmarshal(b, &c) == nil && c.Username != "" && c.Password != "" {
				configured = true
				user = c.Username
			}
		}
		writeJSON(w, 200, map[string]any{"ok": true, "configured": configured, "username": user})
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
		Action   string `json:"action"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "pedido inválido"})
		return
	}
	if in.Action == "remove" {
		_ = os.Remove(qrzCredsPath())
		writeJSON(w, 200, map[string]any{"ok": true, "configured": false, "message": "Credenciais QRZ removidas."})
		return
	}
	u, p := strings.TrimSpace(in.Username), strings.TrimSpace(in.Password)
	if u == "" || p == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "informe usuário e senha QRZ"})
		return
	}
	blob, _ := json.Marshal(map[string]string{"username": u, "password": p})
	if err := writeSetupState("qrz.json", blob); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao salvar credenciais QRZ"})
		return
	}
	// Clear cached profiles so QRZ photos refresh immediately
	opCacheMu.Lock()
	opCache = map[string]*OperatorProfile{}
	opCacheMu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true, "configured": true, "username": u, "message": "Credenciais QRZ salvas com segurança."})
}

// ---- Expert Interactive Web Terminal ---------------------------------------

func expertTerminalHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	var in struct {
		Command string `json:"command"`
		Cwd     string `json:"cwd"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "comando inválido"})
		return
	}
	cmdStr := strings.TrimSpace(in.Command)
	if cmdStr == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "digite um comando"})
		return
	}
	cwd := strings.TrimSpace(in.Cwd)
	if cwd == "" {
		cwd = "/"
	}
	if st, err := os.Stat(cwd); err != nil || !st.IsDir() {
		cwd = "/"
	}

	// Track directory changes across invocations cleanly via a sentinel line
	const marker = "__PU2PNY_CWD__"
	wrapped := fmt.Sprintf("cd %q 2>/dev/null || cd /\n%s\n__rc=$?\nprintf '\\n%s%%s\\n' \"$PWD\"\nexit $__rc", cwd, cmdStr, marker)

	start := time.Now()
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", wrapped)
	cmd.Env = append(os.Environ(), "TERM=xterm", "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin")
	rawOut, err := cmd.CombinedOutput()
	elapsedMs := int(time.Since(start).Milliseconds())

	exitCode := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			exitCode = 124
		}
	}

	outStr := string(rawOut)
	newCwd := cwd
	if idx := strings.LastIndex(outStr, "\n"+marker); idx >= 0 {
		tail := strings.TrimSpace(outStr[idx+1+len(marker):])
		if tail != "" {
			newCwd = strings.SplitN(tail, "\n", 2)[0]
		}
		outStr = outStr[:idx]
	}
	// Limit output size to keep browser terminal fast on Raspberry Pi Zero
	if len(outStr) > 64*1024 {
		outStr = outStr[:64*1024] + "\n... [saída truncada em 64 KB]"
	}
	writeJSON(w, 200, map[string]any{
		"ok":         true,
		"command":    cmdStr,
		"cwd":        newCwd,
		"output":     sanitize(outStr),
		"exit_code":  exitCode,
		"elapsed_ms": elapsedMs,
	})
}
