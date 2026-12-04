// pu2pnyd-lean OTA + relatório carimbado (PU2PNY-V2 base enxuta, busybox).
//
// OTA de software para a base lean: baixa um pacote assinado por SHA-256 de uma
// release do GitHub, faz backup dos arquivos atuais, aplica e reinicia por reboot
// (a base busybox não tem systemd; o boot enxuto é rápido, então reboot é o caminho
// mais confiável). Rollback restaura o último backup e reinicia. Sem Python.
//
// TEST. HW=NOT_VERIFIED: aplicar/rollback/reboot só se provam no hardware real.
package main

import (
	"archive/tar"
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
	"time"
)

// Canal OTA: tag rolante cujo asset manifest.json aponta sempre para o pacote atual.
const (
	otaManifestURL = "https://github.com/PU2PNY/PU2PNY-V2/releases/download/lean-ota-pizerow/manifest.json"
	otaVersionFile = "/etc/pu2pny/version"
	otaStateDir    = "/var/lib/pu2pny"
	otaBackupDir   = "/var/lib/pu2pny/ota-backup"
)

// Alvos permitidos no pacote OTA da base lean (default-deny fora disto).
var otaAllowedRoots = []string{"/www/", "/usr/local/bin/", "/usr/local/sbin/", "/etc/pu2pny/", "/etc/init.d/"}

var secretRe = regexp.MustCompile(`(?i)(pass(word|wd)?|senha|token|secret|api[_-]?key|passcode|psk)\s*[:=]\s*(.+)`)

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

// identity lê indicativo e nome do perfil salvo, se houver.
func identity() (callsign, name string) {
	for _, p := range []string{otaStateDir + "/config.json", otaStateDir + "/identity.json", otaStateDir + "/profile.json", otaStateDir + "/last-active-profile.json"} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var m map[string]any
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		// aceita variações de chave; perfil pode estar aninhado em "profile"
		src := m
		if pm, ok := m["profile"].(map[string]any); ok {
			src = pm
		}
		get := func(keys ...string) string {
			for _, k := range keys {
				if v, ok := src[k]; ok {
					if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
						return strings.TrimSpace(s)
					}
				}
			}
			return ""
		}
		if callsign == "" {
			callsign = get("callsign", "call", "indicativo")
		}
		if name == "" {
			name = get("name", "operator", "operador", "nome")
		}
	}
	return callsign, name
}

func currentVersion() string {
	if v := strings.TrimSpace(readFile(otaVersionFile)); v != "" {
		return v
	}
	return appVersion
}

// stampedReport = cabeçalho carimbado (indicativo + nome + data) + relatório base
// + seções extras, tudo sanitizado, para o operador enviar ao desenvolvedor.
func stampedReport() string {
	call, name := identity()
	if call == "" {
		call = "—"
	}
	if name == "" {
		name = "—"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "=== PU2PNY-V2 — RELATÓRIO COMPLETO (TESTE) ===\n")
	fmt.Fprintf(&b, "indicativo: %s\n", call)
	fmt.Fprintf(&b, "nome: %s\n", name)
	fmt.Fprintf(&b, "data (UTC): %s\n", time.Now().UTC().Format(time.RFC3339))
	fmt.Fprintf(&b, "data (local): %s\n", time.Now().Format("2006-01-02 15:04:05 -07:00"))
	fmt.Fprintf(&b, "versão: %s\nhostname: %s\n", currentVersion(), hostname())
	fmt.Fprintf(&b, "==============================================\n\n")

	b.WriteString(buildReport())

	// seções extras úteis para diagnosticar tela/rede/hardware na base lean
	b.WriteString("\n")
	for _, s := range []struct{ title string; argv []string }{
		{"i2cdetect -y 1 (OLED no barramento?)", []string{"i2cdetect", "-y", "1"}},
		{"i2cdetect -y 2", []string{"i2cdetect", "-y", "2"}},
		{"dispositivos serial/i2c", []string{"ls", "-l", "/dev/ttyAMA0", "/dev/serial0", "/dev/i2c-1", "/dev/i2c-2"}},
		{"lsmod", []string{"lsmod"}},
		{"dmesg (fim)", []string{"dmesg"}},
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
	// estado persistente do PU2PNY (sanitizado)
	if entries, err := os.ReadDir(otaStateDir); err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			data := readFile(filepath.Join(otaStateDir, e.Name()))
			if len(data) > 4000 {
				data = data[:4000] + "\n...[cortado]..."
			}
			fmt.Fprintf(&b, "[%s]\n%s\n\n", otaStateDir+"/"+e.Name(), sanitize(data))
		}
	}
	return sanitize(b.String())
}

// ---- OTA -------------------------------------------------------------------

type otaManifest struct {
	Schema  int    `json:"schema"`
	Version string `json:"version"`
	Package string `json:"package"` // URL do -update.tar.gz na release
	Sha256  string `json:"sha256"`  // do pacote
	Notes   string `json:"notes"`
}

func httpGet(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d em %s", resp.StatusCode, url)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

func fetchManifest(ctx context.Context) (*otaManifest, error) {
	b, err := httpGet(ctx, otaManifestURL, 1<<20)
	if err != nil {
		return nil, err
	}
	var m otaManifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("manifest inválido: %w", err)
	}
	if m.Schema != 1 || m.Version == "" || m.Package == "" || len(m.Sha256) != 64 {
		return nil, fmt.Errorf("manifest incompleto")
	}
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

// applyPackage: baixa, confere SHA-256, faz backup e aplica. NÃO reinicia (o
// chamador decide). Retorna o diretório de backup criado.
func applyPackage(ctx context.Context, m *otaManifest) (string, error) {
	raw, err := httpGet(ctx, m.Package, 64<<20)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != strings.ToLower(m.Sha256) {
		return "", fmt.Errorf("SHA-256 do pacote não confere")
	}
	// lê manifest.json + payload/ do tar.gz
	type pf struct {
		target string
		data   []byte
		mode   os.FileMode
	}
	var files []pf
	gz, err := gzip.NewReader(strings.NewReader(string(raw)))
	if err != nil {
		return "", err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if !strings.HasPrefix(h.Name, "payload/") {
			continue
		}
		target := "/" + strings.TrimPrefix(h.Name, "payload/")
		if !otaAllowed(target) {
			return "", fmt.Errorf("alvo fora da allowlist: %s", target)
		}
		data, err := io.ReadAll(io.LimitReader(tr, 64<<20))
		if err != nil {
			return "", err
		}
		files = append(files, pf{target: target, data: data, mode: os.FileMode(h.Mode) & 0o777})
	}
	if len(files) == 0 {
		return "", fmt.Errorf("pacote sem payload")
	}
	// backup dos arquivos que existem hoje
	ts := time.Now().UTC().Format("20060102T150405Z")
	bdir := filepath.Join(otaBackupDir, ts)
	if err := os.MkdirAll(bdir, 0o700); err != nil {
		return "", err
	}
	for _, f := range files {
		if cur, err := os.ReadFile(f.target); err == nil {
			dst := filepath.Join(bdir, strings.TrimPrefix(f.target, "/"))
			_ = os.MkdirAll(filepath.Dir(dst), 0o755)
			if err := os.WriteFile(dst, cur, 0o644); err != nil {
				return "", fmt.Errorf("backup falhou em %s: %w", f.target, err)
			}
		}
	}
	// aplica de forma atômica (tmp + rename no mesmo diretório)
	for _, f := range files {
		if f.mode == 0 {
			f.mode = 0o644
		}
		if err := os.MkdirAll(filepath.Dir(f.target), 0o755); err != nil {
			return "", err
		}
		tmp := f.target + ".pny-ota.tmp"
		if err := os.WriteFile(tmp, f.data, f.mode); err != nil {
			return "", err
		}
		if err := os.Rename(tmp, f.target); err != nil {
			_ = os.Remove(tmp)
			return "", err
		}
	}
	_ = os.MkdirAll(filepath.Dir(otaVersionFile), 0o755)
	_ = os.WriteFile(otaVersionFile, []byte(m.Version+"\n"), 0o644)
	return bdir, nil
}

func restoreBackup(name string) error {
	if name == "" {
		bs := listBackups()
		if len(bs) == 0 {
			return fmt.Errorf("sem ponto de retorno")
		}
		name = bs[0]
	}
	bdir := filepath.Join(otaBackupDir, filepath.Base(name))
	root := filepath.Clean(bdir)
	return filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		target := "/" + rel
		if !otaAllowed(target) {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		tmp := target + ".pny-ota.tmp"
		if err := os.WriteFile(tmp, data, 0o644); err != nil {
			return err
		}
		return os.Rename(tmp, target)
	})
}

func scheduleReboot() {
	go func() {
		time.Sleep(800 * time.Millisecond)
		_, _ = run(5*time.Second, "reboot")
	}()
}

func otaUpdateHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()

	if r.Method == http.MethodGet {
		resp := map[string]any{"current": currentVersion(), "backups": listBackups(), "channel": "lean-ota-pizerow"}
		if m, err := fetchManifest(ctx); err == nil {
			resp["latest"] = m.Version
			resp["available"] = m.Version != currentVersion()
			resp["notes"] = m.Notes
		} else {
			resp["latest"] = currentVersion()
			resp["available"] = false
			resp["check_error"] = err.Error()
		}
		writeJSON(w, 200, resp)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "GET ou POST", 405)
		return
	}
	var in struct {
		Action string `json:"action"`
		Backup string `json:"backup"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in)
	switch in.Action {
	case "check":
		m, err := fetchManifest(ctx)
		if err != nil {
			writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error(), "current": currentVersion()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "current": currentVersion(), "latest": m.Version, "available": m.Version != currentVersion(), "notes": m.Notes})
	case "install":
		m, err := fetchManifest(ctx)
		if err != nil {
			writeJSON(w, 200, map[string]any{"ok": false, "error": "sem atualização: " + err.Error()})
			return
		}
		bdir, err := applyPackage(ctx, m)
		if err != nil {
			writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "installed": m.Version, "backup": filepath.Base(bdir), "rebooting": true})
		scheduleReboot()
	case "rollback":
		if err := restoreBackup(in.Backup); err != nil {
			writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "rebooting": true})
		scheduleReboot()
	default:
		writeJSON(w, 400, map[string]any{"ok": false, "error": "ação inválida (use check/install/rollback)"})
	}
}

// diagDownloadHandler serve o relatório carimbado como arquivo .txt para baixar.
func diagDownloadHandler(w http.ResponseWriter, r *http.Request) {
	call, _ := identity()
	if call == "" {
		call = "pu2pny"
	}
	fname := fmt.Sprintf("pu2pny-diagnostico-%s-%s.txt", strings.ToLower(call), time.Now().UTC().Format("20060102T150405Z"))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+fname+"\"")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, stampedReport())
}
