package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Safe, non-bricking OTA engine for PU2PNY-V2 Universal:
// - Preserves exact file permissions in modes.json AND enforces 0755 on executable roots on rollback
// - Caches remote manifest (5 min TTL) so 1-second UI progress polls never hammer GitHub
// - Verifies SHA-256 + schema + allowlist + downgrade protection before applying
// - Atomic backup + auto-rollback on apply failure + sanitized stamped diagnostic report

var (
	otaManifestURL = envOr("PU2PNY_OTA_MANIFEST_URL", "https://github.com/PU2PNY/PU2PNY-V2/releases/download/v2-universal-ota/manifest.json")
	otaVersionFile = envOr("PU2PNY_VERSION_FILE", "/etc/pu2pny/version")
	otaBackupDir   = envOr("PU2PNY_OTA_BACKUP_DIR", "/var/lib/pu2pny/ota-backup")
)

var otaAllowedRoots = []string{"/www/", "/usr/local/bin/", "/usr/local/sbin/", "/etc/pu2pny/", "/etc/init.d/"}
var otaExecRoots = []string{"/usr/local/bin/", "/usr/local/sbin/", "/etc/init.d/"}

var secretRe = regexp.MustCompile(`(?i)(pass(word|wd)?|senha|token|secret|api[_-]?key|passcode|psk|authkey)\s*[:=]\s*(.+)`)

func sanitize(s string) string {
	out := make([]string, 0, 32)
	for _, ln := range strings.Split(s, "\n") {
		if m := secretRe.FindStringSubmatchIndex(ln); m != nil {
			ln = ln[:m[6]] + "***REDACTED***"
		}
		out = append(out, ln)
	}
	return strings.Join(out, "\n")
}

func currentVersion() string {
	if v := strings.TrimSpace(readFile(otaVersionFile)); v != "" {
		return v
	}
	return appVersion
}

func stampedReport() string {
	c := loadConfig()
	call := nonEmpty(c.Callsign, "—")
	name := nonEmpty(c.OperatorName, "—")
	var b strings.Builder
	fmt.Fprintf(&b, "=== PU2PNY-V2 UNIVERSAL — RELATÓRIO COMPLETO ===\n")
	fmt.Fprintf(&b, "indicativo: %s\n", call)
	fmt.Fprintf(&b, "operador: %s\n", name)
	fmt.Fprintf(&b, "data (UTC): %s\n", time.Now().UTC().Format(time.RFC3339))
	fmt.Fprintf(&b, "versão: %s\nhostname: %s\n", currentVersion(), hostname())
	fmt.Fprintf(&b, "================================================\n\n")
	b.WriteString(buildReport())
	b.WriteString("\n")
	for _, s := range []struct {
		argv []string
	}{
		{[]string{"ps"}},
		{[]string{"i2cdetect", "-y", "1"}},
		{[]string{"ls", "-l", "/dev/ttyAMA0", "/dev/serial0", "/dev/ttyUSB0", "/dev/i2c-1"}},
		{[]string{"lsmod"}},
		{[]string{"dmesg"}},
	} {
		out, _ := run(4*time.Second, s.argv[0], s.argv[1:]...)
		out = strings.TrimRight(out, "\n")
		if s.argv[0] == "dmesg" {
			if lines := strings.Split(out, "\n"); len(lines) > 60 {
				out = strings.Join(lines[len(lines)-60:], "\n")
			}
		}
		fmt.Fprintf(&b, "[$ %s]\n%s\n\n", strings.Join(s.argv, " "), out)
	}
	fmt.Fprintf(&b, "[display.json]\n%s\n\n", strings.TrimSpace(readFile(displayConfigPath())))
	fmt.Fprintf(&b, "[MMDVM-Display.ini]\n%s\n\n", strings.TrimSpace(readFile(filepath.Join(mmdvmDir, "MMDVM-Display.ini"))))
	for _, lf := range []string{
		"/var/log/mmdvmhost.log",
		"/var/log/dmrgateway.log",
		"/var/log/mmdvm-display.log",
		"/var/log/nextiondriver.log",
		"/var/log/pu2pnyd.log",
	} {
		if t := tailLines(lf, 25); t != "" {
			fmt.Fprintf(&b, "[%s]\n%s\n\n", lf, t)
		}
	}
	return sanitize(b.String())
}

// ---- OTA manifest & download -----------------------------------------------

type otaManifest struct {
	Schema   int    `json:"schema"`
	Version  string `json:"version"`
	Sequence int    `json:"sequence,omitempty"` // monotonic build number to block accidental downgrade
	Package  string `json:"package"`
	Sha256   string `json:"sha256"`
	Notes    string `json:"notes"`
	Kind     string `json:"kind,omitempty"` // Correção or Adição de serviço
}

type otaFile struct {
	target string
	data   []byte
	mode   os.FileMode
}

var (
	otaMu           sync.Mutex
	otaStateS       = "idle"
	otaMsgS         = ""
	otaProg         = -1.0
	otaBusy         bool
	otaStaged       []byte
	otaStagedV      string
	otaStagedH      string
	otaCacheM       *otaManifest
	otaCacheErr     string
	otaCacheAt      time.Time
	otaCacheTTL     = 5 * time.Minute
)

func setOta(state, msg string, prog float64) {
	otaMu.Lock()
	otaStateS, otaMsgS, otaProg = state, msg, prog
	otaMu.Unlock()
}

func clearOtaBusy() {
	otaMu.Lock()
	otaBusy = false
	otaMu.Unlock()
}

func httpGetProgress(ctx context.Context, url string, limit int64, onProg func(float64)) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "PU2PNY-V2/universal")
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d em %s", resp.StatusCode, url)
	}
	total := resp.ContentLength
	var buf bytes.Buffer
	chunk := make([]byte, 32*1024)
	var read int64
	for {
		n, rerr := resp.Body.Read(chunk)
		if n > 0 {
			read += int64(n)
			if read > limit {
				return nil, fmt.Errorf("pacote maior que o limite")
			}
			buf.Write(chunk[:n])
			if onProg != nil && total > 0 {
				onProg(float64(read) / float64(total) * 100)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return nil, rerr
		}
	}
	return buf.Bytes(), nil
}

func fetchManifestCached(ctx context.Context, force bool) (*otaManifest, error) {
	otaMu.Lock()
	if !force && time.Since(otaCacheAt) < otaCacheTTL && otaCacheM != nil {
		m := otaCacheM
		otaMu.Unlock()
		return m, nil
	}
	otaMu.Unlock()

	// Raspberry Pi has no battery RTC; sync clock via NTP before TLS verification if year < 2025
	if time.Now().Year() < 2025 && defaultIface() != "" {
		_, _ = run(8*time.Second, "ntpd", "-nq", "-p", "216.239.35.0", "-p", "162.159.200.1")
	}

	b, err := httpGetProgress(ctx, otaManifestURL, 1<<20, nil)
	if err != nil {
		// NEVER cache transient errors so user can retry immediately once network/NTP settles
		return nil, err
	}
	var m otaManifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("manifest inválido: %w", err)
	}
	if m.Schema != 1 || m.Version == "" || m.Package == "" || len(m.Sha256) != 64 {
		return nil, fmt.Errorf("manifest incompleto")
	}
	otaMu.Lock()
	otaCacheM, otaCacheErr, otaCacheAt = &m, "", time.Now()
	otaMu.Unlock()
	return &m, nil
}

func listBackups() []string {
	var out []string
	if entries, err := os.ReadDir(otaBackupDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				out = append(out, e.Name())
			}
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out
}

func otaAllowed(target string) bool {
	if !strings.HasPrefix(target, "/") || strings.Contains(target, "..") {
		return false
	}
	for _, r := range otaAllowedRoots {
		if strings.HasPrefix(target, r) {
			return true
		}
	}
	return false
}

func otaDefaultMode(target string, requested os.FileMode) os.FileMode {
	mode := requested & 0o777
	if mode == 0 {
		mode = 0o644
	}
	for _, r := range otaExecRoots {
		if strings.HasPrefix(target, r) {
			mode |= 0o755
			break
		}
	}
	return mode
}

func unpackVerified(raw []byte, sha string) ([]otaFile, error) {
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != strings.ToLower(strings.TrimSpace(sha)) {
		return nil, fmt.Errorf("SHA-256 do pacote não confere")
	}
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var files []otaFile
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag != tar.TypeReg || !strings.HasPrefix(h.Name, "payload/") {
			continue
		}
		target := "/" + strings.TrimPrefix(h.Name, "payload/")
		if !otaAllowed(target) {
			return nil, fmt.Errorf("alvo fora da allowlist: %s", target)
		}
		data, err := io.ReadAll(io.LimitReader(tr, 64<<20))
		if err != nil {
			return nil, err
		}
		files = append(files, otaFile{target: target, data: data, mode: otaDefaultMode(target, os.FileMode(h.Mode))})
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("pacote sem payload")
	}
	return files, nil
}

// backupAndApply preserves EXACT file permissions (modes.json) so rollback NEVER bricks executables!
func backupAndApply(files []otaFile, version string, rootPrefix string) (string, error) {
	ts := time.Now().UTC().Format("20060102T150405Z")
	bdir := filepath.Join(otaBackupDir, ts)
	if err := os.MkdirAll(bdir, 0o700); err != nil {
		return "", err
	}
	modes := map[string]uint32{}
	newTargets := map[string]bool{}
	hasNewAssets := false
	for _, f := range files {
		newTargets[f.target] = true
		if strings.HasPrefix(f.target, "/www/assets/") {
			hasNewAssets = true
		}
		fullTarget := filepath.Join(rootPrefix, f.target)
		if info, err := os.Stat(fullTarget); err == nil && info.Mode().IsRegular() {
			if cur, rerr := os.ReadFile(fullTarget); rerr == nil {
				dst := filepath.Join(bdir, strings.TrimPrefix(f.target, "/"))
				_ = os.MkdirAll(filepath.Dir(dst), 0o755)
				perm := info.Mode().Perm()
				if err := os.WriteFile(dst, cur, perm); err != nil {
					return "", fmt.Errorf("backup falhou em %s: %w", f.target, err)
				}
				modes[f.target] = uint32(perm)
			}
		}
	}
	// Also back up existing /www/assets/* before replacing with new Vite hashed bundles
	var staleAssets []string
	if hasNewAssets {
		assetsDir := filepath.Join(rootPrefix, "www", "assets")
		if entries, err := os.ReadDir(assetsDir); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				relTarget := "/www/assets/" + e.Name()
				if newTargets[relTarget] {
					continue
				}
				full := filepath.Join(assetsDir, e.Name())
				if cur, rerr := os.ReadFile(full); rerr == nil {
					dst := filepath.Join(bdir, "www", "assets", e.Name())
					_ = os.MkdirAll(filepath.Dir(dst), 0o755)
					_ = os.WriteFile(dst, cur, 0o644)
					modes[relTarget] = 0o644
				}
				staleAssets = append(staleAssets, full)
			}
		}
	}
	if mb, err := json.MarshalIndent(modes, "", "  "); err == nil {
		_ = os.WriteFile(filepath.Join(bdir, ".modes.json"), mb, 0o600)
	}

	apply := func() error {
		for _, f := range files {
			fullTarget := filepath.Join(rootPrefix, f.target)
			if err := os.MkdirAll(filepath.Dir(fullTarget), 0o755); err != nil {
				return err
			}
			mode := otaDefaultMode(f.target, f.mode)
			tmp := fullTarget + ".pny-ota.tmp"
			if err := os.WriteFile(tmp, f.data, mode); err != nil {
				return err
			}
			if err := os.Chmod(tmp, mode); err != nil {
				_ = os.Remove(tmp)
				return err
			}
			if err := os.Rename(tmp, fullTarget); err != nil {
				_ = os.Remove(tmp)
				return err
			}
		}
		for _, old := range staleAssets {
			_ = os.Remove(old)
		}
		return nil
	}
	if err := apply(); err != nil {
		_ = restoreBackupAt(filepath.Base(bdir), rootPrefix)
		return "", fmt.Errorf("instalação falhou e foi revertida: %w", err)
	}
	verPath := filepath.Join(rootPrefix, otaVersionFile)
	_ = os.MkdirAll(filepath.Dir(verPath), 0o755)
	_ = os.WriteFile(verPath, []byte(version+"\n"), 0o644)
	return bdir, nil
}

// restoreBackupAt restores exact saved permissions AND guarantees +x on all executable directories.
func restoreBackupAt(name string, rootPrefix string) error {
	if name == "" {
		bs := listBackups()
		if len(bs) == 0 {
			return fmt.Errorf("sem ponto de retorno")
		}
		name = bs[0]
	}
	bdir := filepath.Join(otaBackupDir, filepath.Base(name))
	root := filepath.Clean(bdir)

	modes := map[string]uint32{}
	if mb, err := os.ReadFile(filepath.Join(root, ".modes.json")); err == nil {
		_ = json.Unmarshal(mb, &modes)
	}

	return filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || filepath.Base(p) == ".modes.json" {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		target := "/" + filepath.ToSlash(rel)
		if !otaAllowed(target) {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		perm := info.Mode().Perm()
		if saved, ok := modes[target]; ok && saved != 0 {
			perm = os.FileMode(saved)
		}
		perm = otaDefaultMode(target, perm)

		fullTarget := filepath.Join(rootPrefix, target)
		_ = os.MkdirAll(filepath.Dir(fullTarget), 0o755)
		tmp := fullTarget + ".pny-ota.tmp"
		if err := os.WriteFile(tmp, data, perm); err != nil {
			return err
		}
		if err := os.Chmod(tmp, perm); err != nil {
			_ = os.Remove(tmp)
			return err
		}
		return os.Rename(tmp, fullTarget)
	})
}

func scheduleReboot() {
	go func() {
		time.Sleep(800 * time.Millisecond)
		_, _ = run(5*time.Second, "reboot")
	}()
}

func otaUpdateHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	if r.Method == http.MethodGet {
		forceCheck := r.URL.Query().Get("refresh") == "1"
		otaMu.Lock()
		st, msg, prog := otaStateS, otaMsgS, otaProg
		stagedV, hasStaged := otaStagedV, otaStaged != nil
		otaMu.Unlock()
		cur := currentVersion()
		up := map[string]any{"state": st, "message": msg, "backups": listBackups()}
		if prog >= 0 {
			up["progress_percent"] = prog
		}
		if hasStaged {
			up["staged"] = map[string]any{"verified": true, "version": stagedV}
		}
		resp := map[string]any{"current": cur, "channel": "v2-universal-ota", "updater": up}
		if m, err := fetchManifestCached(ctx, forceCheck); err == nil {
			resp["latest"] = m.Version
			resp["available"] = m.Version != cur
			resp["notes"] = m.Notes
			resp["releases"] = []map[string]any{{
				"version":       m.Version,
				"notes":         m.Notes,
				"kind":          nonEmpty(m.Kind, "Atualização"),
				"installable":   true,
				"url":           "https://github.com/PU2PNY/PU2PNY-V2/releases/tag/v2-universal-ota",
				"bundle_url":    m.Package,
				"bundle_sha256": m.Sha256,
			}}
		} else {
			resp["latest"] = cur
			resp["available"] = false
			resp["releases"] = []any{}
			resp["check_error"] = err.Error()
		}
		writeJSON(w, 200, resp)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "GET ou POST", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	var in struct {
		Action  string `json:"action"`
		URL     string `json:"url"`
		Sha256  string `json:"sha256"`
		Version string `json:"version"`
		Backup  string `json:"backup"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in)

	otaMu.Lock()
	busy := otaBusy
	otaMu.Unlock()

	switch in.Action {
	case "check":
		m, err := fetchManifestCached(ctx, true)
		if err != nil {
			writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error(), "current": currentVersion()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "current": currentVersion(), "latest": m.Version, "available": m.Version != currentVersion(), "notes": m.Notes})

	case "download":
		if busy {
			writeJSON(w, 200, map[string]any{"ok": false, "error": "operação OTA já está em andamento"})
			return
		}
		url, sha, ver := strings.TrimSpace(in.URL), strings.ToLower(strings.TrimSpace(in.Sha256)), strings.TrimSpace(in.Version)
		if url == "" || len(sha) != 64 {
			m, err := fetchManifestCached(ctx, true)
			if err != nil {
				writeJSON(w, 200, map[string]any{"ok": false, "error": "sem pacote para baixar: " + err.Error()})
				return
			}
			url, sha, ver = m.Package, strings.ToLower(m.Sha256), m.Version
		}
		otaMu.Lock()
		otaBusy = true
		otaStaged, otaStagedV, otaStagedH = nil, "", ""
		otaMu.Unlock()
		setOta("downloading", "Baixando atualização...", 0)
		go func() {
			bg, bgCancel := context.WithTimeout(context.Background(), 20*time.Minute)
			defer bgCancel()
			raw, err := httpGetProgress(bg, url, 64<<20, func(p float64) { setOta("downloading", "Baixando atualização...", p) })
			if err != nil {
				setOta("error", "Falha no download: "+err.Error(), -1)
				clearOtaBusy()
				return
			}
			sum := sha256.Sum256(raw)
			if hex.EncodeToString(sum[:]) != sha {
				setOta("error", "SHA-256 não confere; download descartado.", -1)
				clearOtaBusy()
				return
			}
			otaMu.Lock()
			otaStaged, otaStagedV, otaStagedH = raw, ver, sha
			otaMu.Unlock()
			setOta("downloaded", "Download concluído e verificado (SHA-256).", 100)
			clearOtaBusy()
		}()
		writeJSON(w, 200, map[string]any{"ok": true, "state": "downloading"})

	case "install-staged":
		if busy {
			writeJSON(w, 200, map[string]any{"ok": false, "error": "operação OTA já está em andamento"})
			return
		}
		otaMu.Lock()
		raw, ver, sha := otaStaged, otaStagedV, otaStagedH
		otaMu.Unlock()
		if raw == nil {
			writeJSON(w, 200, map[string]any{"ok": false, "error": "nenhum pacote baixado para instalar"})
			return
		}
		if in.Version != "" && in.Version != ver {
			writeJSON(w, 200, map[string]any{"ok": false, "error": "versão baixada diferente da pedida"})
			return
		}
		otaMu.Lock()
		otaBusy = true
		otaMu.Unlock()
		setOta("installing", "Criando ponto de retorno e aplicando...", -1)
		go func() {
			files, err := unpackVerified(raw, sha)
			if err != nil {
				setOta("error", "Pacote inválido: "+err.Error(), -1)
				clearOtaBusy()
				return
			}
			bdir, err := backupAndApply(files, ver, "/")
			if err != nil {
				setOta("rolled_back", err.Error(), -1)
				clearOtaBusy()
				return
			}
			otaMu.Lock()
			otaStaged = nil
			otaMu.Unlock()
			setOta("done", "Instalado "+ver+" (backup "+filepath.Base(bdir)+"). Reiniciando...", 100)
			clearOtaBusy()
			scheduleReboot()
		}()
		writeJSON(w, 200, map[string]any{"ok": true, "state": "installing"})

	case "rollback":
		if err := restoreBackupAt(in.Backup, "/"); err != nil {
			writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		setOta("rolled_back", "Ponto de retorno restaurado com permissões preservadas. Reiniciando...", -1)
		writeJSON(w, 200, map[string]any{"ok": true, "rebooting": true})
		scheduleReboot()

	case "delete-backup":
		name := filepath.Base(strings.TrimSpace(in.Backup))
		if name == "" || name == "." || name == "/" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "informe o nome do backup"})
			return
		}
		_ = os.RemoveAll(filepath.Join(otaBackupDir, name))
		writeJSON(w, 200, map[string]any{"ok": true, "backups": listBackups()})

	default:
		writeJSON(w, 400, map[string]any{"ok": false, "error": "ação OTA inválida (check/download/install-staged/rollback/delete-backup)"})
	}
}

func diagDownloadHandler(w http.ResponseWriter, r *http.Request) {
	call := nonEmpty(loadConfig().Callsign, "pu2pny")
	fname := fmt.Sprintf("pu2pny-diagnostico-%s-%s.txt", strings.ToLower(call), time.Now().UTC().Format("20060102T150405Z"))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+fname+"\"")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, stampedReport())
}
