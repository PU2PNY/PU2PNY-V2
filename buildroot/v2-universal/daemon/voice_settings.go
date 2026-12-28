package main

import (
	"encoding/json"
	"net/http"
	"strings"
)

// Voice announcements of the hotspot, chosen in Expert. The file is separate from
// config.json because the radio files are written with that one locked.

type VoiceSettings struct {
	HourOff  bool   `json:"hour_off"`
	MorseOff bool   `json:"morse_off"`
	Lang     string `json:"lang"` // empty: same language as the panel
}

// Recordings published with the official gateways.
var voiceLangs = []string{"pt_PT", "en_US", "en_GB", "es_ES", "fr_FR", "de_DE", "it_IT", "pl_PL", "se_SE", "no_NO", "dk_DK"}

func loadVoiceSettings() VoiceSettings {
	var v VoiceSettings
	_ = json.Unmarshal([]byte(readFile(setupStatePath("voice.json"))), &v)
	if !validVoiceLang(v.Lang) {
		v.Lang = ""
	}
	return v
}

func validVoiceLang(l string) bool {
	for _, x := range voiceLangs {
		if x == l {
			return true
		}
	}
	return false
}

func voiceLang() string {
	if l := loadVoiceSettings().Lang; l != "" {
		return l
	}
	switch strings.ToLower(strings.TrimSpace(readFile(setupStatePath("language")))) {
	case "en":
		return "en_GB"
	case "es":
		return "es_ES"
	}
	return "pt_PT"
}

// voiceLangCode is the language name each gateway understands. There is no Portuguese
// recording for P25, NXDN and M17, nor a Norwegian one for M17: those use English.
func voiceLangCode(mode string) string {
	l := voiceLang()
	switch mode {
	case "dmr":
		return l
	case "dstar":
		return map[string]string{"pt_PT": "portugues", "en_US": "english_us", "en_GB": "english_uk", "es_ES": "espanol", "fr_FR": "francais",
			"de_DE": "deutsch", "it_IT": "italiano", "pl_PL": "polski", "se_SE": "svenska", "no_NO": "norsk", "dk_DK": "dansk"}[l]
	}
	if l == "pt_PT" || (mode == "m17" && l == "no_NO") {
		return "en_GB"
	}
	return l
}

func voiceHandler(w http.ResponseWriter, r *http.Request) {
	reply := func() {
		c, v := loadConfig(), loadVoiceSettings()
		writeJSON(w, 200, map[string]any{"ok": true, "hour": !v.HourOff, "morse": !v.MorseOff, "lang": v.Lang, "langs": voiceLangs,
			"hour_voice": strings.EqualFold(c.Protocol, "DSTAR")})
	}
	if r.Method == http.MethodGet {
		reply()
		return
	}
	if r.Method != http.MethodPost || !requireOrigin(w, r) {
		if r.Method != http.MethodPost {
			http.Error(w, "GET or POST", http.StatusMethodNotAllowed)
		}
		return
	}
	var in struct {
		Action string  `json:"action"`
		Hour   *bool   `json:"hour"`
		Morse  *bool   `json:"morse"`
		Lang   *string `json:"lang"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in) != nil || (in.Lang != nil && *in.Lang != "" && !validVoiceLang(*in.Lang)) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "escolha inválida"})
		return
	}
	if in.Action == "test" {
		if err := sayTime(); err != nil {
			writeJSON(w, 409, map[string]any{"ok": false, "error": "Não foi possível falar a hora: " + err.Error() + "."})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "message": "Hora enviada para o rádio."})
		return
	}
	old := loadVoiceSettings()
	v := old
	if in.Hour != nil {
		v.HourOff = !*in.Hour
	}
	if in.Morse != nil {
		v.MorseOff = !*in.Morse
	}
	if in.Lang != nil {
		v.Lang = *in.Lang
	}
	b, _ := json.Marshal(v)
	if writeSetupState("voice.json", b) != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "não foi possível salvar"})
		return
	}
	// The spoken time needs nothing else. Morse and language are read by the radio
	// programs when they start; a radio the operator turned off stays off.
	if v.MorseOff != old.MorseOff || v.Lang != old.Lang {
		if c := loadConfig(); c.Callsign != "" {
			_ = writeAllRadioConfigs(c)
			if procAlive("MMDVM-Host") {
				go restartRadio()
			}
		}
	}
	reply()
}
