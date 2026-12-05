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

// otaFile = um arquivo do payload a aplicar.
type otaFile struct {
	target string
	data   []byte
	mode   os.FileMode
}

// Estado do atualizador em duas fases, exposto ao painel (system.html lê updater{...}).
var (
	otaMu      sync.Mutex
	otaStateS  = "idle"
	otaMsgS    = ""
	otaProg    = -1.0  // -1 = sem barra de progresso
	otaBusy    bool    // uma operação por vez
	otaStaged  []byte  // bundle já baixado e verificado, pronto para instalar
	otaStagedV string  // versão do bundle staged
	otaStagedH string  // sha-256 do bundle staged
)

func setOta(state, msg string, prog float64) {
	otaMu.Lock()
	otaStateS, otaMsgS, otaProg = state, msg, prog
	otaMu.Unlock()
}

func clearBusy() { otaMu.Lock(); otaBusy = false; otaMu.Unlock() }

// httpGetProgress baixa reportando o percentual via onProg (quando há Content-Length).
func httpGetProgress(ctx context.Context, url string, limit int64, onProg func(float64)) ([]byte, error) {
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
	total := resp.ContentLength
	var buf bytes.Buffer
	chunk := make([]byte, 64<<10)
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

// unpackVerified confere o SHA-256 do bundle e extrai os arquivos de payload/.
func unpackVerified(raw []byte, sha string) ([]otaFile, error) {
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != strings.ToLower(sha) {
		return nil, fmt.Errorf("SHA-256 do pacote não confere")
	}
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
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
		files = append(files, otaFile{target: target, data: data, mode: os.FileMode(h.Mode) & 0o777})
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("pacote sem payload")
	}
	return files, nil
}

// backupAndApply faz backup dos arquivos atuais, aplica os novos de forma atômica
// e, se a aplicação falhar no meio, restaura o backup recém-criado (auto-rollback).
func backupAndApply(files []otaFile, version string) (string, error) {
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
	apply := func() error {
		for _, f := range files {
			mode := f.mode
			if mode == 0 {
				mode = 0o644
			}
			if err := os.MkdirAll(filepath.Dir(f.target), 0o755); err != nil {
				return err
			}
			tmp := f.target + ".pny-ota.tmp"
			if err := os.WriteFile(tmp, f.data, mode); err != nil {
				return err
			}
			if err := os.Rename(tmp, f.target); err != nil {
				_ = os.Remove(tmp)
				return err
			}
		}
		return nil
	}
	if err := apply(); err != nil {
		_ = restoreBackup(filepath.Base(bdir)) // reverte o que já foi aplicado
		return "", fmt.Errorf("instalação falhou e foi revertida: %w", err)
	}
	_ = os.MkdirAll(filepath.Dir(otaVersionFile), 0o755)
	_ = os.WriteFile(otaVersionFile, []byte(version+"\n"), 0o644)
	return bdir, nil
}

// applyPackage (uma fase): baixa, verifica, faz backup e aplica. NÃO reinicia.
func applyPackage(ctx context.Context, m *otaManifest) (string, error) {
	raw, err := httpGet(ctx, m.Package, 64<<20)
	if err != nil {
		return "", err
	}
	files, err := unpackVerified(raw, m.Sha256)
	if err != nil {
		return "", err
	}
	return backupAndApply(files, m.Version)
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
	ctx, cancel := context.WithTimeout(r.Context(), 100*time.Second)
	defer cancel()

	if r.Method == http.MethodGet {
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
		resp := map[string]any{"current": cur, "channel": "lean-ota-pizerow", "updater": up}
		if m, err := fetchManifest(ctx); err == nil {
			resp["latest"] = m.Version
			resp["available"] = m.Version != cur
			resp["notes"] = m.Notes
			resp["releases"] = []map[string]any{{
				"version":       m.Version,
				"notes":         m.Notes,
				"installable":   true,
				"url":           "https://github.com/PU2PNY/PU2PNY-V2/releases/tag/lean-ota-pizerow",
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
		http.Error(w, "GET ou POST", 405)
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
		m, err := fetchManifest(ctx)
		if err != nil {
			writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error(), "current": currentVersion()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "current": currentVersion(), "latest": m.Version, "available": m.Version != currentVersion(), "notes": m.Notes})

	case "download": // fase 1: baixa em segundo plano e verifica (não aplica nada)
		if busy {
			writeJSON(w, 200, map[string]any{"ok": false, "error": "operação em andamento"})
			return
		}
		url, sha, ver := strings.TrimSpace(in.URL), strings.ToLower(strings.TrimSpace(in.Sha256)), in.Version
		if url == "" || len(sha) != 64 {
			m, err := fetchManifest(ctx)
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
				clearBusy()
				return
			}
			sum := sha256.Sum256(raw)
			if hex.EncodeToString(sum[:]) != sha {
				setOta("error", "SHA-256 não confere; download descartado.", -1)
				clearBusy()
				return
			}
			otaMu.Lock()
			otaStaged, otaStagedV, otaStagedH = raw, ver, sha
			otaMu.Unlock()
			setOta("downloaded", "Download concluído e verificado (SHA-256).", 100)
			clearBusy()
		}()
		writeJSON(w, 200, map[string]any{"ok": true, "state": "downloading"})

	case "install-staged": // fase 2: aplica o que já foi baixado (com auto-rollback)
		if busy {
			writeJSON(w, 200, map[string]any{"ok": false, "error": "operação em andamento"})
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
				clearBusy()
				return
			}
			bdir, err := backupAndApply(files, ver)
			if err != nil {
				setOta("rolled_back", err.Error(), -1) // backupAndApply já restaurou
				clearBusy()
				return
			}
			otaMu.Lock()
			otaStaged = nil
			otaMu.Unlock()
			setOta("done", "Instalado "+ver+" (backup "+filepath.Base(bdir)+"). Reiniciando...", 100)
			clearBusy()
			scheduleReboot()
		}()
		writeJSON(w, 200, map[string]any{"ok": true, "state": "installing"})

	case "install": // uma fase: baixa e aplica direto (fallback por API)
		if busy {
			writeJSON(w, 200, map[string]any{"ok": false, "error": "operação em andamento"})
			return
		}
		m, err := fetchManifest(ctx)
		if err != nil {
			writeJSON(w, 200, map[string]any{"ok": false, "error": "sem atualização: " + err.Error()})
			return
		}
		bdir, err := applyPackage(ctx, m)
		if err != nil {
			setOta("rolled_back", err.Error(), -1)
			writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		setOta("done", "Instalado "+m.Version+". Reiniciando...", 100)
		writeJSON(w, 200, map[string]any{"ok": true, "installed": m.Version, "backup": filepath.Base(bdir), "rebooting": true})
		scheduleReboot()

	case "rollback":
		if err := restoreBackup(in.Backup); err != nil {
			writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		setOta("rolled_back", "Ponto de retorno restaurado. Reiniciando...", -1)
		writeJSON(w, 200, map[string]any{"ok": true, "rebooting": true})
		scheduleReboot()

	default:
		writeJSON(w, 400, map[string]any{"ok": false, "error": "ação inválida (use check/download/install-staged/rollback)"})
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
