package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Native Go operator lookup (RadioID.net API + public QRZ profile photo with 7-day disk cache,
// matching XLX-Modern-Dashboard's public photo architecture — zero QRZ login required)
// and Expert interactive web terminal for PU2PNY-V2 Universal.

type OperatorProfile struct {
	Callsign    string    `json:"callsign"`
	ID          string    `json:"id,omitempty"`
	Name        string    `json:"name,omitempty"`
	City        string    `json:"city,omitempty"`
	State       string    `json:"state,omitempty"`
	Country     string    `json:"country,omitempty"`
	CountryCode string    `json:"country_code,omitempty"`
	PhotoURL    string    `json:"photo_url,omitempty"`
	Updated     string    `json:"updated,omitempty"`
	cachedAt    time.Time
}

type photoCacheMeta struct {
	Callsign  string `json:"callsign"`
	Photo     bool   `json:"photo"`
	File      string `json:"file,omitempty"`
	FetchedAt int64  `json:"fetched_at"`
}

const (
	qrzPositiveTTL = 7 * 24 * time.Hour
	qrzNegativeTTL = 12 * time.Hour
	qrzPublicUA    = "XLX-Modern-Dashboard-QRZ/1.0"
)

var (
	photoCacheDirEnv = strings.TrimSpace(os.Getenv("PU2PNY_PHOTO_CACHE_DIR"))
	photoCacheDir    = envOr("PU2PNY_PHOTO_CACHE_DIR", "/var/lib/pu2pny/qrz-photos")
	xlxQRZBaseURL    = envOr("PU2PNY_XLX_QRZ_URL", "https://xlx026.net/api/qrz-photo.php")
	opCacheMu        sync.Mutex
	opCache          = map[string]*OperatorProfile{}
	opInFlight       = map[string]bool{}
	opLookupWG       sync.WaitGroup
	opLookupCtxMu    sync.Mutex
	opLookupCtx      context.Context
	opLookupCancel   context.CancelFunc
	opCallRx         = regexp.MustCompile(`^[A-Z0-9]{3,12}(?:/[A-Z0-9]{1,6})?$`)
	opIDRx           = regexp.MustCompile(`^[0-9]{5,9}$`)
	ogImageRx1       = regexp.MustCompile(`(?i)<meta\s+[^>]*property=["']og:image["'][^>]*content=["']([^"']+)["']`)
	ogImageRx2       = regexp.MustCompile(`(?i)<meta\s+[^>]*content=["']([^"']+)["'][^>]*property=["']og:image["']`)
	qrzMyPicRx       = regexp.MustCompile(`(?i)<img[^>]+id=["']mypic["'][^>]+src=["']([^"']+)["']`)
	qrzNameRx        = regexp.MustCompile(`(?i)<span[^>]+class=["'][^"']*csgn[^"']*["'][^>]*>[^<]*</span>\s*<[^>]+>([^<]{3,64})<`)
	hamqthPicRx      = regexp.MustCompile(`(?i)https://(?:www\.)?hamqth\.com/images/[^"' <>]+\.(?:jpg|jpeg|png|webp)`)
)

func currentOpLookupCtx() context.Context {
	opLookupCtxMu.Lock()
	defer opLookupCtxMu.Unlock()
	if opLookupCtx == nil {
		opLookupCtx, opLookupCancel = context.WithCancel(context.Background())
	}
	return opLookupCtx
}

func resetOperatorLookups() {
	opLookupCtxMu.Lock()
	if opLookupCancel != nil {
		opLookupCancel()
	}
	opLookupCtx, opLookupCancel = context.WithCancel(context.Background())
	opLookupCtxMu.Unlock()
	opLookupWG.Wait()
}

func photoCacheDirPath() string {
	if photoCacheDirEnv != "" {
		return photoCacheDir
	}
	if setupDataDir != "" && setupDataDir != "/var/lib/pu2pny" && photoCacheDir == "/var/lib/pu2pny/qrz-photos" {
		return filepath.Join(setupDataDir, "qrz-photos")
	}
	return photoCacheDir
}

func sanitizeCallBase(call string) string {
	call = strings.ToUpper(strings.TrimSpace(call))
	if i := strings.IndexByte(call, '/'); i > 0 {
		call = call[:i]
	}
	var b strings.Builder
	for i := 0; i < len(call); i++ {
		ch := call[i]
		if (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') {
			b.WriteByte(ch)
		}
	}
	return b.String()
}

var countryCodeMap = map[string]string{
	"brazil": "BR", "brasil": "BR", "united states": "US", "usa": "US",
	"united kingdom": "GB", "england": "GB", "portugal": "PT", "spain": "ES",
	"france": "FR", "germany": "DE", "italy": "IT", "argentina": "AR",
	"uruguay": "UY", "paraguay": "PY", "chile": "CL", "bolivia": "BO",
	"peru": "PE", "colombia": "CO", "mexico": "MX", "canada": "CA",
	"japan": "JP", "australia": "AU", "new zealand": "NZ", "netherlands": "NL",
	"belgium": "BE", "switzerland": "CH", "austria": "AT", "poland": "PL",
	"norway": "NO", "sweden": "SE", "denmark": "DK", "finland": "FI",
	"ireland": "IE", "south africa": "ZA", "venezuela": "VE", "ecuador": "EC",
}

func operatorPhotoPath(call string) string {
	safe := strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(call)), "/", "_")
	return filepath.Join(photoCacheDirPath(), safe+".img")
}

func operatorPhotoMetaPath(call string) string {
	safe := strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(call)), "/", "_")
	return filepath.Join(photoCacheDirPath(), safe+".json")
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

type localDMREntry struct {
	Callsign string
	Name     string
	City     string
	State    string
	Country  string
}

var (
	localDMRMu     sync.Mutex
	localDMRByID   map[string]localDMREntry
	localDMRByCall map[string]localDMREntry
	localDMRLoaded time.Time
)

func invalidateLocalDMRCache() {
	localDMRMu.Lock()
	localDMRByID = nil
	localDMRByCall = nil
	localDMRLoaded = time.Time{}
	localDMRMu.Unlock()
}

func loadLocalDMRIndexLocked() {
	if localDMRByID != nil && time.Since(localDMRLoaded) <= 10*time.Minute {
		return
	}
	p := filepath.Join(hostsDataDir(), "DMRIds.dat")
	b, err := os.ReadFile(p)
	if err != nil || len(b) == 0 {
		return
	}
	byID := make(map[string]localDMREntry, 8192)
	byCall := make(map[string]localDMREntry, 8192)
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// Supports both tab-separated RadioID dmrid.dat and space-separated lines
		parts := strings.Split(line, "\t")
		if len(parts) < 2 {
			parts = strings.Fields(line)
		}
		if len(parts) < 2 || !opIDRx.MatchString(strings.TrimSpace(parts[0])) {
			continue
		}
		id := strings.TrimSpace(parts[0])
		cs := strings.ToUpper(strings.TrimSpace(parts[1]))
		ent := localDMREntry{Callsign: cs}
		if len(parts) >= 3 {
			ent.Name = strings.TrimSpace(parts[2])
		}
		if len(parts) >= 4 {
			ent.City = strings.TrimSpace(parts[3])
		}
		if len(parts) >= 5 {
			ent.State = strings.TrimSpace(parts[4])
		}
		if len(parts) >= 6 {
			ent.Country = strings.TrimSpace(parts[5])
		}
		byID[id] = ent
		if _, exists := byCall[cs]; !exists {
			byCall[cs] = ent
		}
	}
	localDMRByID = byID
	localDMRByCall = byCall
	localDMRLoaded = time.Now()
}

func lookupLocalDMRCall(dmrID string) string {
	dmrID = strings.TrimSpace(dmrID)
	if !opIDRx.MatchString(dmrID) {
		return ""
	}
	localDMRMu.Lock()
	defer localDMRMu.Unlock()
	loadLocalDMRIndexLocked()
	if localDMRByID != nil {
		return localDMRByID[dmrID].Callsign
	}
	return ""
}

func lookupLocalDMREntry(key string) (localDMREntry, bool) {
	key = strings.ToUpper(strings.TrimSpace(key))
	if key == "" {
		return localDMREntry{}, false
	}
	localDMRMu.Lock()
	defer localDMRMu.Unlock()
	loadLocalDMRIndexLocked()
	if opIDRx.MatchString(key) && localDMRByID != nil {
		e, ok := localDMRByID[key]
		return e, ok
	}
	if localDMRByCall != nil {
		e, ok := localDMRByCall[key]
		return e, ok
	}
	return localDMREntry{}, false
}

func httpFetchPublic(ctx context.Context, rawURL, accept string, limit int64) ([]byte, error) {
	// Prefer system curl (OpenSSL TLS fingerprint, identical to PHP curl_exec in XLX-Modern-Dashboard)
	// when fetching public QRZ pages/images so Cloudflare/WAF sees a standard libcurl client.
	if strings.Contains(rawURL, "qrz.com") {
		if curlPath, err := exec.LookPath("curl"); err == nil {
			cctx, cancel := context.WithTimeout(ctx, 6*time.Second)
			defer cancel()
			cmd := exec.CommandContext(cctx, curlPath,
				"-fsSL", "--max-redirs", "3",
				"--connect-timeout", "3", "--max-time", "5",
				"-A", qrzPublicUA,
				"-H", "Accept: "+accept,
				rawURL,
			)
			if out, err := cmd.Output(); err == nil && len(out) > 0 {
				if int64(len(out)) > limit {
					out = out[:limit]
				}
				return out, nil
			}
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", qrzPublicUA)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	client := &http.Client{Timeout: 6 * time.Second}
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

func readPhotoMeta(call string) *photoCacheMeta {
	b, err := os.ReadFile(operatorPhotoMetaPath(call))
	if err != nil {
		return nil
	}
	var m photoCacheMeta
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return &m
}

func writePhotoMeta(call string, m photoCacheMeta) {
	dir := photoCacheDirPath()
	_ = os.MkdirAll(dir, 0o755)
	if b, err := json.Marshal(m); err == nil {
		_ = writeFileAtomicSync(operatorPhotoMetaPath(call), b, 0o644)
	}
}

func prunePhotoCache(maxImgs int) {
	dir := photoCacheDirPath()
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type imgFile struct {
		name string
		mod  time.Time
	}
	var imgs []imgFile
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".img") {
			continue
		}
		if fi, err := e.Info(); err == nil {
			imgs = append(imgs, imgFile{name: e.Name(), mod: fi.ModTime()})
		}
	}
	if len(imgs) <= maxImgs {
		return
	}
	sort.Slice(imgs, func(i, j int) bool { return imgs[i].mod.Before(imgs[j].mod) })
	for i := 0; i < len(imgs)-maxImgs; i++ {
		_ = os.Remove(filepath.Join(dir, imgs[i].name))
		meta := strings.TrimSuffix(imgs[i].name, ".img") + ".json"
		_ = os.Remove(filepath.Join(dir, meta))
	}
}

func validImageBytes(b []byte) bool {
	if len(b) < 16 {
		return false
	}
	isJPEG := b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF
	isPNG := b[0] == 0x89 && b[1] == 'P' && b[2] == 'N' && b[3] == 'G'
	isWEBP := string(b[:4]) == "RIFF"
	isGIF := string(b[:4]) == "GIF8"
	return isJPEG || isPNG || isWEBP || isGIF
}

func extractQRZPublicImageURL(pageHTML string) string {
	for _, rx := range []*regexp.Regexp{ogImageRx1, ogImageRx2, qrzMyPicRx} {
		if m := rx.FindStringSubmatch(pageHTML); m != nil {
			cand := html.UnescapeString(strings.TrimSpace(m[1]))
			u, err := url.Parse(cand)
			if err != nil || u.Scheme != "https" {
				continue
			}
			host := strings.ToLower(u.Hostname())
			if host == "cdn-bio.qrz.com" || host == "files.qrz.com" ||
				(host == "s3.amazonaws.com" && strings.HasPrefix(u.Path, "/files.qrz.com/")) {
				return cand
			}
		}
	}
	return ""
}

func qrzPublicPhotoURL(call string, ver int64) string {
	return "/api/qrz-photo?callsign=" + url.QueryEscape(call) + "&image=1&v=" + strconv.FormatInt(ver, 10)
}

func fetchQRZPhotoFromXLX(ctx context.Context, call string) ([]byte, bool) {
	if strings.TrimSpace(xlxQRZBaseURL) == "" {
		return nil, false
	}
	metaURL := xlxQRZBaseURL + "?callsign=" + url.QueryEscape(call)
	raw, err := httpFetchPublic(ctx, metaURL, "application/json", 64*1024)
	if err != nil {
		return nil, false
	}
	var res struct {
		OK    bool   `json:"ok"`
		Photo bool   `json:"photo"`
		URL   string `json:"url"`
	}
	if json.Unmarshal(raw, &res) != nil || !res.OK || !res.Photo {
		return nil, false
	}
	imgURL := xlxQRZBaseURL + "?callsign=" + url.QueryEscape(call) + "&image=1"
	imgBytes, err := httpFetchPublic(ctx, imgURL, "image/avif,image/webp,image/apng,image/*,*/*;q=0.8", 3<<20)
	if err != nil || !validImageBytes(imgBytes) {
		return nil, false
	}
	return imgBytes, true
}

// fetchQRZPhoto fetches the operator's PUBLIC QRZ profile photo (no login required)
// with a 7-day positive disk cache and 12-hour negative cache, matching XLX026's qrz-photo.php.
func fetchQRZPhoto(ctx context.Context, call string) string {
	call = sanitizeCallBase(call)
	if !opCallRx.MatchString(call) {
		return ""
	}
	dest := operatorPhotoPath(call)
	now := time.Now()
	meta := readPhotoMeta(call)

	// 1. Fresh positive or negative cache hit
	if st, err := os.Stat(dest); err == nil && st.Size() > 64 {
		age := time.Since(st.ModTime())
		ver := st.ModTime().Unix()
		if meta != nil && meta.FetchedAt > 0 {
			age = now.Sub(time.Unix(meta.FetchedAt, 0))
			ver = meta.FetchedAt
		}
		if age >= 0 && age < qrzPositiveTTL {
			return qrzPublicPhotoURL(call, ver)
		}
	} else if meta != nil && !meta.Photo && meta.FetchedAt > 0 {
		age := now.Sub(time.Unix(meta.FetchedAt, 0))
		if age >= 0 && age < qrzNegativeTTL {
			return ""
		}
	}

	var imgBytes []byte

	// 2. Primary source: XLX026 public QRZ photo endpoint (avoids Cloudflare blocks on datacenter/ISP IPs)
	if b, ok := fetchQRZPhotoFromXLX(ctx, call); ok {
		imgBytes = b
	}

	// 3. Secondary source: direct public QRZ bio page (cdn-bio.qrz.com / files.qrz.com)
	if len(imgBytes) == 0 {
		imgURL := ""
		if page, err := httpFetchPublic(ctx, "https://www.qrz.com/db/"+url.PathEscape(call), "text/html,application/xhtml+xml", 768*1024); err == nil {
			imgURL = extractQRZPublicImageURL(string(page))
		}
		// 4. Tertiary public fallback: HamQTH (no login required)
		if imgURL == "" {
			if page, err := httpFetchPublic(ctx, "https://www.hamqth.com/"+url.PathEscape(call), "text/html,application/xhtml+xml", 512*1024); err == nil {
				if m := hamqthPicRx.FindString(string(page)); m != "" {
					imgURL = m
				}
			}
		}
		if imgURL != "" {
			if b, err := httpFetchPublic(ctx, imgURL, "image/avif,image/webp,image/apng,image/*,*/*;q=0.8", 3<<20); err == nil && validImageBytes(b) {
				imgBytes = b
			}
		}
	}

	if len(imgBytes) == 0 {
		// Stale-while-error: keep serving existing cached photo if we already have one on disk!
		if st, err := os.Stat(dest); err == nil && st.Size() > 64 {
			return qrzPublicPhotoURL(call, st.ModTime().Unix())
		}
		writePhotoMeta(call, photoCacheMeta{Callsign: call, Photo: false, FetchedAt: now.Unix()})
		return ""
	}
	dir := photoCacheDirPath()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	if err := writeFileAtomicSync(dest, imgBytes, 0o644); err == nil {
		ts := now.Unix()
		writePhotoMeta(call, photoCacheMeta{Callsign: call, Photo: true, File: filepath.Base(dest), FetchedAt: ts})
		prunePhotoCache(250)
		return qrzPublicPhotoURL(call, ts)
	}
	return ""
}

func operatorCacheFresh(p *OperatorProfile) bool {
	if p == nil {
		return false
	}
	age := time.Since(p.cachedAt)
	if p.PhotoURL != "" && p.Name != "" {
		return age < 6*time.Hour
	}
	// If photo/name is still missing (e.g. lookup ran right after boot before Internet), retry in 5 min
	return age < 5*time.Minute
}

func lookupOperator(ctx context.Context, key string) *OperatorProfile {
	key = strings.ToUpper(strings.TrimSpace(key))
	if key == "" || (!opCallRx.MatchString(key) && !opIDRx.MatchString(key)) {
		return nil
	}
	opCacheMu.Lock()
	if cached, ok := opCache[key]; ok && operatorCacheFresh(cached) {
		cp := *cached
		opCacheMu.Unlock()
		return &cp
	}
	opCacheMu.Unlock()

	prof := &OperatorProfile{
		Updated:  time.Now().UTC().Format(time.RFC3339),
		cachedAt: time.Now(),
	}
	if opIDRx.MatchString(key) {
		prof.ID = key
		if ent, ok := lookupLocalDMREntry(key); ok {
			prof.Callsign = ent.Callsign
			prof.Name = ent.Name
			prof.City = ent.City
			prof.State = ent.State
			prof.Country = ent.Country
		}
	} else {
		prof.Callsign = key
		if ent, ok := lookupLocalDMREntry(key); ok {
			prof.Name = ent.Name
			prof.City = ent.City
			prof.State = ent.State
			prof.Country = ent.Country
		}
	}

	field := "callsign"
	lookupKey := key
	if opIDRx.MatchString(key) {
		field = "id"
	} else if i := strings.IndexByte(key, '/'); i > 0 {
		lookupKey = key[:i]
	}
	apiURL := "https://radioid.net/api/dmr/user/?" + field + "=" + url.QueryEscape(lookupKey)
	if raw, err := httpFetchPublic(ctx, apiURL, "application/json", 512*1024); err == nil {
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
				if strings.EqualFold(cand.Callsign, lookupKey) || formatAnyID(cand.ID) == lookupKey {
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
			if fullName != "" {
				prof.Name = fullName
			}
			if strings.TrimSpace(r.City) != "" {
				prof.City = strings.TrimSpace(r.City)
			}
			if strings.TrimSpace(r.State) != "" {
				prof.State = strings.TrimSpace(r.State)
			}
			if strings.TrimSpace(r.Country) != "" {
				prof.Country = strings.TrimSpace(r.Country)
			}
			cc := strings.ToUpper(strings.TrimSpace(r.CountryCode))
			if len(cc) != 2 {
				cc = countryCodeMap[strings.ToLower(prof.Country)]
			}
			prof.CountryCode = cc
		}
	}
	if prof.CountryCode == "" && prof.Country != "" {
		prof.CountryCode = countryCodeMap[strings.ToLower(prof.Country)]
	}
	// Brazilian callsign prefix fallback if offline
	if prof.CountryCode == "" && len(prof.Callsign) >= 2 {
		switch prof.Callsign[:2] {
		case "PP", "PQ", "PR", "PS", "PT", "PU", "PV", "PW", "PX", "PY", "ZV", "ZW", "ZX", "ZY", "ZZ":
			prof.CountryCode = "BR"
			if prof.Country == "" {
				prof.Country = "Brasil"
			}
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
	if p, ok := opCache[key]; ok && operatorCacheFresh(p) {
		cp := *p
		opCacheMu.Unlock()
		return &cp
	}
	if !opInFlight[key] {
		opInFlight[key] = true
		parentCtx := currentOpLookupCtx()
		opLookupWG.Add(1)
		go func(pctx context.Context, k string) {
			defer opLookupWG.Done()
			defer func() {
				opCacheMu.Lock()
				delete(opInFlight, k)
				opCacheMu.Unlock()
			}()
			ctx, cancel := context.WithTimeout(pctx, 10*time.Second)
			defer cancel()
			if prof := lookupOperator(ctx, k); prof != nil {
				broadcastLiveSSE()
			}
		}(parentCtx, key)
	}
	if p, ok := opCache[key]; ok {
		cp := *p
		opCacheMu.Unlock()
		return &cp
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
	dir := photoCacheDirPath()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao criar diretório de fotos"})
		return
	}
	dest := operatorPhotoPath(call)
	if err := writeFileAtomicSync(dest, imgBytes, 0o644); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao gravar foto"})
		return
	}
	ts := time.Now().Unix()
	writePhotoMeta(call, photoCacheMeta{Callsign: call, Photo: true, File: filepath.Base(dest), FetchedAt: ts})
	photoURL := qrzPublicPhotoURL(sanitizeCallBase(call), ts)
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
	full := filepath.Join(photoCacheDirPath(), name)
	data, err := os.ReadFile(full)
	if err != nil || len(data) < 16 {
		http.NotFound(w, r)
		return
	}
	ct := http.DetectContentType(data)
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// qrzPhotoAPIHandler implements the exact XLX026 qrz-photo.php contract:
//   - GET /api/qrz-photo?callsign=PU2PNY         -> {"ok":true,"callsign":"PU2PNY","photo":true,"url":"/api/qrz-photo?callsign=PU2PNY&image=1&v=...","cache":"hit|miss|stale"}
//   - GET /api/qrz-photo?callsign=PU2PNY&image=1 -> binary image with 7-day immutable Cache-Control
func qrzPhotoAPIHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	call := sanitizeCallBase(r.URL.Query().Get("callsign"))
	if call == "" {
		call = sanitizeCallBase(r.URL.Query().Get("q"))
	}
	wantImage := r.URL.Query().Get("image") == "1"
	if !opCallRx.MatchString(call) {
		if wantImage {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, 400, map[string]any{"ok": false, "photo": false, "error": "invalid callsign"})
		return
	}

	dest := operatorPhotoPath(call)
	meta := readPhotoMeta(call)
	now := time.Now()
	cacheState := "miss"
	freshHit := false
	if st, err := os.Stat(dest); err == nil && st.Size() > 64 {
		age := time.Since(st.ModTime())
		if meta != nil && meta.FetchedAt > 0 {
			age = now.Sub(time.Unix(meta.FetchedAt, 0))
		}
		if age >= 0 && age < qrzPositiveTTL {
			cacheState = "hit"
			freshHit = true
		} else {
			cacheState = "stale"
		}
	} else if meta != nil && !meta.Photo && meta.FetchedAt > 0 {
		if age := now.Sub(time.Unix(meta.FetchedAt, 0)); age >= 0 && age < qrzNegativeTTL {
			if wantImage {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "callsign": call, "photo": false, "url": "", "cache": "hit"})
			return
		}
	}

	photoURL := ""
	if freshHit {
		ver := int64(0)
		if meta != nil && meta.FetchedAt > 0 {
			ver = meta.FetchedAt
		} else if st, err := os.Stat(dest); err == nil {
			ver = st.ModTime().Unix()
		}
		photoURL = qrzPublicPhotoURL(call, ver)
	} else {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		photoURL = fetchQRZPhoto(ctx, call)
	}

	if wantImage {
		data, err := os.ReadFile(dest)
		if err != nil || len(data) < 16 || photoURL == "" {
			http.NotFound(w, r)
			return
		}
		ct := http.DetectContentType(data)
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write(data)
		}
		return
	}

	writeJSON(w, 200, map[string]any{
		"ok":       true,
		"callsign": call,
		"photo":    photoURL != "",
		"url":      photoURL,
		"cache":    cacheState,
	})
}

func qrzCredsHandler(w http.ResponseWriter, r *http.Request) {
	dir := photoCacheDirPath()
	if r.Method == http.MethodGet {
		cached := 0
		if ents, err := os.ReadDir(dir); err == nil {
			for _, e := range ents {
				if strings.HasSuffix(e.Name(), ".img") {
					cached++
				}
			}
		}
		writeJSON(w, 200, map[string]any{
			"ok":            true,
			"mode":          "public_qrz_7d",
			"cache_days":    7,
			"cached_photos": cached,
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
		Action string `json:"action"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in)
	if in.Action == "clear-cache" {
		if ents, err := os.ReadDir(dir); err == nil {
			for _, e := range ents {
				_ = os.Remove(filepath.Join(dir, e.Name()))
			}
		}
		opCacheMu.Lock()
		opCache = map[string]*OperatorProfile{}
		opCacheMu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "message": "Cache de fotos públicas limpo. As fotos serão recarregadas automaticamente."})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "mode": "public_qrz_7d", "message": "Fotos públicas do QRZ ativas automaticamente com cache de 7 dias (sem login)."})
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
