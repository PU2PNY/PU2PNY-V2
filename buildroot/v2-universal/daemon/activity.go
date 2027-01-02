package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Diary of everything that happens in the hotspot, for the report: what the person asked
// for, what worked, what failed and what took too long. It is written to the card in groups
// of a few minutes. Passwords, keys and conversations never come here.

const (
	activityMax  = 160 * 1024
	slowPanel    = 1500 * time.Millisecond
	activityWait = 3 * time.Minute
)

var (
	actMu  sync.Mutex
	actBuf []string
)

func activityPath() string { return setupStatePath("activity.log") }

// note kinds: OK, ERRO, AVISO, LENTO, AÇÃO.
func note(kind, format string, a ...any) {
	msg := strings.Join(strings.Fields(fmt.Sprintf(format, a...)), " ")
	line := fmt.Sprintf("%s (ligado há %ds)  %-5s  %s", time.Now().Format("2006-01-02 15:04:05"), uptimeSec(), kind, msg)
	actMu.Lock()
	defer actMu.Unlock()
	if len(actBuf) >= 1000 { // the card is not accepting: keep the newest
		actBuf = actBuf[500:]
	}
	actBuf = append(actBuf, sanitize(line))
}

func flushActivity() {
	actMu.Lock()
	defer actMu.Unlock()
	if len(actBuf) == 0 {
		return
	}
	_ = os.MkdirAll(dataDir, 0o755)
	path, text := activityPath(), strings.Join(actBuf, "\n")+"\n"
	if st, err := os.Stat(path); err == nil && st.Size() > activityMax {
		old := readFile(path)
		old = old[len(old)/2:]
		_ = writeSetupState("activity.log", []byte(old[strings.IndexByte(old, '\n')+1:]))
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, err = f.WriteString(text)
	if f.Close() == nil && err == nil {
		actBuf = nil
	}
}

func activityLines() []string {
	actMu.Lock()
	defer actMu.Unlock()
	lines := strings.Split(strings.TrimSpace(readFile(activityPath())), "\n")
	if lines[0] == "" {
		lines = nil
	}
	return append(lines, actBuf...)
}

// ---- what the person does in the panel -------------------------------------

type statusWriter struct {
	http.ResponseWriter
	code int
	body bytes.Buffer
}

func (w *statusWriter) WriteHeader(c int) { w.code = c; w.ResponseWriter.WriteHeader(c) }
func (w *statusWriter) Write(b []byte) (int, error) {
	if w.code >= 400 && w.body.Len() < 2048 {
		w.body.Write(b)
	}
	return w.ResponseWriter.Write(b)
}
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_.\- ]{1,40}$`)

// askedFor takes only harmless fields of the request.
func askedFor(r *http.Request) string {
	if r.ContentLength <= 0 || r.ContentLength > 16384 || !strings.Contains(r.Header.Get("Content-Type"), "json") {
		return ""
	}
	b, err := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(b))
	if err != nil {
		return ""
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return ""
	}
	out := ""
	for _, k := range []string{"action", "protocol", "server_name", "module", "mode"} {
		if v, ok := m[k].(string); ok && plainWord.MatchString(v) {
			out += " " + k + "=" + v
		}
	}
	return out
}

var (
	slowMu   sync.Mutex
	slowSeen = map[string]time.Time{}
)

// slowIsNews: the open pages ask the same thing every few seconds; once in 5 minutes is enough.
func slowIsNews(what string) bool {
	slowMu.Lock()
	defer slowMu.Unlock()
	if time.Since(slowSeen[what]) < 5*time.Minute || len(slowSeen) > 200 {
		return false
	}
	slowSeen[what] = time.Now()
	return true
}

func recordPanel(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		// Open connections and files take the time they need; texts are private.
		if !strings.HasPrefix(p, "/api/") || p == "/api/live/events" || strings.HasPrefix(p, "/api/direct/") || p == "/api/config/import" {
			next.ServeHTTP(w, r)
			return
		}
		asked := ""
		if r.Method == http.MethodPost {
			asked = askedFor(r)
		}
		sw := &statusWriter{ResponseWriter: w, code: 200}
		at := time.Now()
		next.ServeHTTP(sw, r)
		took := time.Since(at)
		quiet := r.Method != http.MethodPost || strings.Contains(asked, "action=check")
		what := fmt.Sprintf("painel: %s%s em %.1fs", p, asked, took.Seconds())
		switch {
		case sw.code == http.StatusUnauthorized: // only asks for the password
		case sw.code >= 400:
			var e struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(sw.body.Bytes(), &e)
			note("ERRO", "%s: %d %s", what, sw.code, e.Error)
		case took >= slowPanel && slowIsNews(r.Method+p):
			note("LENTO", "%s", what)
		case !quiet:
			note("AÇÃO", "%s", what)
		}
	})
}

// ---- what happens by itself ------------------------------------------------

// linkDiary writes each change of the connection once. A server that refuses and is asked
// again every ten seconds would fill the diary with the same two lines.
type linkDiary struct {
	now   string
	since time.Time
	seen  map[string]time.Time
}

func (d *linkDiary) step(at time.Time, mode, server, state, reason string) (kind, text string) {
	key := mode + " " + server + " " + state + " " + reason
	if key == d.now {
		return "", ""
	}
	took := at.Sub(d.since)
	first := d.now == ""
	d.now, d.since = key, at
	if d.seen == nil {
		d.seen = map[string]time.Time{}
	}
	if last, ok := d.seen[key]; ok && at.Sub(last) < 10*time.Minute && state != linkConnected {
		return "", ""
	}
	d.seen[key] = at
	if len(d.seen) > 100 {
		d.seen = map[string]time.Time{}
	}
	kind = map[string]string{linkConnected: "OK", linkDisconnected: "ERRO"}[state]
	if kind == "" {
		kind = "AVISO"
	}
	text = fmt.Sprintf("servidor: %s %s %s", mode, server, map[string]string{linkConnected: "conectado", linkConnecting: "conectando", linkDisconnected: "desconectado", linkRunning: "em operação"}[state])
	if reason != "" {
		text += " (" + reason + ")"
	}
	if !first {
		text += fmt.Sprintf(", depois de %.0fs no estado anterior", took.Seconds())
	}
	return kind, text
}

// throttled reads what the Raspberry says about its power supply. -1: not available.
func throttled() int {
	var v int
	if _, err := fmt.Sscanf(readTrim("/sys/devices/platform/soc/soc:firmware/get_throttled"), "%x", &v); err != nil {
		return -1
	}
	return v
}

func watchActivity() {
	note("OK", "hotspot ligado: %s %s, %s", currentRevision(), currentVersion(), raspberryModel())
	var d linkDiary
	var flushed = time.Now()
	hot, weak, full, online, first := false, false, false, false, true
	for {
		time.Sleep(5 * time.Second)
		up := internetHint()
		if first || up != online {
			if up {
				note("OK", "internet funcionando")
			} else if !first {
				note("ERRO", "internet parou")
			}
			online, first = up, false
		}
		c := loadConfig()
		if c.Callsign != "" && c.Protocol != "" {
			l := linkSnapshot(c, up)
			if k, text := d.step(time.Now(), c.Protocol, fmt.Sprint(l["server"]), fmt.Sprint(l["state"]), fmt.Sprint(l["reason"])); k != "" {
				note(k, "%s", text)
			}
		}
		if t := temperatureC(); t >= 78 && !hot {
			hot = true
			note("AVISO", "hotspot muito quente: %.0f °C", t)
		} else if t < 70 {
			hot = false
		}
		if v := throttled(); v > 0 && v&1 != 0 && !weak {
			weak = true
			note("AVISO", "energia fraca: troque a fonte ou o cabo")
		} else if v >= 0 && v&1 == 0 {
			weak = false
		}
		if mb := freeMB("/"); mb >= 0 && mb < 30 && !full {
			full = true
			note("AVISO", "pouco espaço no cartão: %d MB", mb)
		}
		if time.Since(flushed) >= activityWait {
			flushed = time.Now()
			flushActivity()
		}
	}
}

// ---- the first page of the report ------------------------------------------

var linkWhy = map[string]string{
	"login":       "o servidor recusou o ID. Causas comuns: dois hotspots com o mesmo ID, ID não cadastrado ou bloqueio por muitas tentativas",
	"refused":     "o refletor recusou este indicativo",
	"auth":        "a senha ou a chave está errada",
	"config":      "o servidor recusou os dados do hotspot; pode haver outro com o mesmo ID",
	"session":     "o servidor encerrou a conexão",
	"closed":      "o servidor encerrou a conexão",
	"timeout":     "o servidor não responde",
	"timer":       "o servidor não responde",
	"lookup":      "endereço do servidor não encontrado",
	"no_internet": "sem internet",
	"radio_off":   "a placa MMDVM está parada",
	"gateway_off": "o programa que fala com o servidor está parado",
}

func reportSummary(c Config) string {
	var p []string
	add := func(format string, a ...any) { p = append(p, "- "+fmt.Sprintf(format, a...)) }
	online := internetUp()
	if !online {
		add("Sem internet agora.")
	}
	if c.Callsign != "" && radioOff.Load() {
		add("O rádio foi desligado pelo painel.")
	} else if c.Callsign != "" && !procAlive("MMDVM-Host") {
		add("O rádio está PARADO. Último erro: %s", radioLastError())
		if radioRefusedFreq(c) {
			add(freqRefusedMsg)
		}
	}
	l := linkSnapshot(c, online)
	if s := fmt.Sprint(l["state"]); c.Protocol != "" && s != linkConnected && s != linkRunning {
		r := fmt.Sprint(l["reason"])
		add("Servidor %v: %s. %s", l["server"], map[string]string{linkConnecting: "conectando", linkDisconnected: "desconectado"}[s], nonEmpty(linkWhy[r], r))
	}
	if d := loadDisplayConfig(); d.Type == "nextion" && strings.Contains(tailBytes("/var/log/mmdvm-display.log", 4096), "Nextion response timeout") {
		add("A Nextion está escolhida, mas não responde. Pode estar sem cabo ou com o rádio parado.")
	} else if screenProgramsMissing() && procAlive("MMDVM-Host") {
		add("O programa da tela está parado.")
	}
	if v := throttled(); v > 0 {
		if v&1 != 0 {
			add("ENERGIA FRACA agora: troque a fonte ou o cabo.")
		} else if v&(1<<16) != 0 {
			add("Houve energia fraca desde que foi ligado: confira a fonte e o cabo.")
		}
	}
	if t := temperatureC(); t >= 75 {
		add("Temperatura alta: %.0f °C.", t)
	}
	if mb := freeMB("/"); mb >= 0 && mb < 40 {
		add("Pouco espaço no cartão: %d MB.", mb)
	}
	errs, slow := 0, 0
	for _, x := range activityLines() {
		if strings.Contains(x, ")  ERRO ") {
			errs++
		} else if strings.Contains(x, ")  LENTO ") {
			slow++
		}
	}
	if len(p) == 0 {
		p = append(p, "- Nenhum problema encontrado agora.")
	}
	return fmt.Sprintf("[resumo: o que foi encontrado]\n%s\n- No diário abaixo: %d erros e %d demoras.\n\n", strings.Join(p, "\n"), errs, slow)
}

// activityReport has the whole diary, and the delays and errors apart.
func activityReport() string {
	lines := activityLines()
	var bad []string
	for _, x := range lines {
		if strings.Contains(x, ")  ERRO ") || strings.Contains(x, ")  LENTO ") || strings.Contains(x, ")  AVISO ") {
			bad = append(bad, x)
		}
	}
	tail := func(s []string, n int) string {
		return nonEmpty(strings.Join(s[max(0, len(s)-n):], "\n"), "nada registrado")
	}
	return fmt.Sprintf("[erros, avisos e demoras]\n%s\n\n[diário: tudo o que aconteceu]\n%s\n\n", tail(bad, 150), tail(lines, 600))
}
