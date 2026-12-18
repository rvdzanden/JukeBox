package main

// XTTS-v2: optionele, veel natuurlijkere DJ-stem die op de (NVIDIA-)GPU draait.
// Het Python-gedeelte (xtts/xtts_server.py) wordt in de exe meegeleverd en bij de
// start in de map "xtts" gezet. Na installeer-xtts.bat start de jukebox die server
// zelf zodra de DJ-engine op XTTS staat. Lukt XTTS niet, dan valt de client terug
// op Piper.

import (
	"bytes"
	"crypto/sha1"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed xtts/xtts_server.py
var embXttsServer []byte

//go:embed xtts/installeer-xtts.bat
var embXttsInstall []byte

//go:embed xtts/start-xtts.bat
var embXttsStart []byte

//go:embed xtts/installeer-whisper.bat
var embWhisperInstall []byte

//go:embed "xtts/LEES MIJ.txt"
var embXttsReadme []byte

var xttsURL = "http://127.0.0.1:8020"

var (
	xttsMu      sync.Mutex
	xttsCmd     *exec.Cmd
	xttsStarted time.Time
)

func xttsDir() string { return filepath.Join(root, "xtts") }

// writeIfChanged: eigen scripts altijd actueel houden (wél overschrijven, anders
// dan de gebruikersbestanden die ensureFile alleen aanmaakt).
func writeIfChanged(p string, data []byte) {
	if b, err := os.ReadFile(p); err == nil && bytes.Equal(b, data) {
		return
	}
	os.WriteFile(p, data, 0644)
}

func bootstrapXtts() {
	d := xttsDir()
	os.MkdirAll(filepath.Join(d, "stemmen"), 0755)
	writeIfChanged(filepath.Join(d, "xtts_server.py"), embXttsServer)
	writeIfChanged(filepath.Join(d, "installeer-whisper.bat"), embWhisperInstall)
	writeIfChanged(filepath.Join(d, "installeer-xtts.bat"), embXttsInstall)
	writeIfChanged(filepath.Join(d, "start-xtts.bat"), embXttsStart)
	writeIfChanged(filepath.Join(d, "LEES MIJ.txt"), embXttsReadme)
}

func xttsPython() string {
	for _, c := range []string{
		filepath.Join(xttsDir(), ".venv", "Scripts", "python.exe"),
		filepath.Join(xttsDir(), ".venv", "bin", "python"),
	} {
		if fileExists(c) {
			return c
		}
	}
	return ""
}

func xttsInstalled() bool {
	if xttsPython() == "" {
		return false
	}
	if fileExists(filepath.Join(xttsDir(), ".geinstalleerd")) {
		return true
	}
	// oudere installaties zonder markering: kijk of torch en coqui er echt staan
	for _, sp := range []string{filepath.Join(xttsDir(), ".venv", "Lib", "site-packages"), filepath.Join(xttsDir(), ".venv", "lib")} {
		if dirExists(filepath.Join(sp, "torch")) && dirExists(filepath.Join(sp, "TTS")) {
			return true
		}
		if m, _ := filepath.Glob(filepath.Join(sp, "python3*", "site-packages", "TTS")); len(m) > 0 {
			return true
		}
	}
	return false
}

// laatste fout bij het spreken (zichtbaar in de instellingen en de feestcheck)
var xttsLastErr struct {
	sync.Mutex
	msg string
	at  time.Time
}

func setXttsErr(msg string) {
	xttsLastErr.Lock()
	xttsLastErr.msg, xttsLastErr.at = msg, time.Now()
	xttsLastErr.Unlock()
}

// laatste FOUT-regel uit xtts.log (als de server niet draait)
func xttsLogError() string {
	b, err := os.ReadFile(filepath.Join(xttsDir(), "xtts.log"))
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	for i := len(lines) - 1; i >= 0 && i >= len(lines)-40; i-- {
		l := strings.TrimSpace(lines[i])
		if strings.Contains(l, "FOUT") || strings.Contains(l, "Error:") || strings.Contains(l, "Error ") {
			return l
		}
	}
	return ""
}

type xttsHealth struct {
	OK       bool     `json:"ok"`
	Loading  bool     `json:"loading"`
	Error    string   `json:"error"`
	Device   string   `json:"device"`
	Speakers []string `json:"speakers"`
	Custom   []string `json:"custom"`
	Whisper  *bool    `json:"whisper"` // nil = oude server zonder spraakherkenning
}

func xttsGetHealth(timeout time.Duration) (*xttsHealth, error) {
	c := &http.Client{Timeout: timeout}
	resp, err := c.Get(xttsURL + "/health")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var h xttsHealth
	if err := json.NewDecoder(resp.Body).Decode(&h); err != nil {
		return nil, err
	}
	return &h, nil
}

// ensureXtts start de XTTS-server als hij geïnstalleerd is maar nog niet draait.
func ensureXtts() {
	if !xttsInstalled() {
		return
	}
	if _, err := xttsGetHealth(800 * time.Millisecond); err == nil {
		return
	}
	xttsMu.Lock()
	defer xttsMu.Unlock()
	if xttsCmd != nil && xttsCmd.ProcessState == nil && time.Since(xttsStarted) < 3*time.Minute {
		return // is al aan het opstarten
	}
	if !xttsStarted.IsZero() && time.Since(xttsStarted) < time.Minute {
		return // net nog geprobeerd (bv. direct gecrasht): niet blijven herstarten
	}
	logf, _ := os.Create(filepath.Join(xttsDir(), "xtts.log"))
	cmd := exec.Command(xttsPython(), "xtts_server.py", "--port", "8020")
	cmd.Dir = xttsDir()
	cmd.Env = append(os.Environ(), "TTS_HOME="+filepath.Join(xttsDir(), "model"), "PYTHONIOENCODING=utf-8")
	if logf != nil {
		cmd.Stdout, cmd.Stderr = logf, logf
	}
	if err := cmd.Start(); err != nil {
		fmt.Println("  XTTS starten mislukt:", err)
		return
	}
	xttsCmd, xttsStarted = cmd, time.Now()
	fmt.Println("  XTTS-server gestart (model laden duurt ±20-40 s, log: xtts\\xtts.log)")
	go func() { cmd.Wait(); logf.Close() }()
}

func stopXtts() {
	xttsMu.Lock()
	defer xttsMu.Unlock()
	if xttsCmd != nil && xttsCmd.Process != nil && xttsCmd.ProcessState == nil {
		xttsCmd.Process.Kill()
	}
}

// Bij het opstarten: XTTS alvast starten als de opgeslagen instellingen erom vragen.
func autostartXtts() {
	b, err := os.ReadFile(filepath.Join(root, "settings.json"))
	if err != nil {
		return
	}
	var s struct {
		Dj       bool   `json:"dj"`
		DjEngine string `json:"djEngine"`
	}
	if json.Unmarshal(b, &s) == nil && s.DjEngine == "xtts" {
		go ensureXtts()
	}
}

// xttsProbe laat de XTTS-server echt een woord uitspreken (niet alleen 'draait hij').
func xttsProbe(speaker string) (time.Duration, error) {
	body, _ := json.Marshal(map[string]interface{}{"text": "Test.", "lang": "nl", "speaker": speaker})
	c := &http.Client{Timeout: 30 * time.Second}
	t0 := time.Now()
	resp, err := c.Post(xttsURL+"/tts", "application/json", bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != 200 {
		var j struct {
			Error string `json:"error"`
		}
		json.Unmarshal(b, &j)
		if j.Error == "" {
			j.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		setXttsErr(j.Error)
		return 0, fmt.Errorf("%s", j.Error)
	}
	return time.Since(t0), nil
}

func handleXttsStatus(w http.ResponseWriter, r *http.Request) {
	out := map[string]interface{}{"installed": xttsInstalled(), "running": false}
	if r.URL.Query().Get("start") == "1" {
		go ensureXtts()
	}
	if h, err := xttsGetHealth(1200 * time.Millisecond); err == nil {
		out["running"] = true
		out["ok"] = h.OK
		out["loading"] = h.Loading
		out["error"] = h.Error
		out["device"] = h.Device
		out["speakers"] = h.Speakers
		out["custom"] = h.Custom
	} else {
		xttsMu.Lock()
		starting := xttsCmd != nil && xttsCmd.ProcessState == nil && time.Since(xttsStarted) < 3*time.Minute
		xttsMu.Unlock()
		out["loading"] = starting
		if !starting {
			out["error"] = xttsLogError()
		}
	}
	xttsLastErr.Lock()
	if xttsLastErr.msg != "" && time.Since(xttsLastErr.at) < 10*time.Minute {
		out["lastError"] = xttsLastErr.msg
		out["lastErrorAgo"] = int(time.Since(xttsLastErr.at).Seconds())
	}
	xttsLastErr.Unlock()
	jsonOut(w, out)
}

// synthXtts haalt één stuk tekst op bij de XTTS-server en cachet het ruwe resultaat.
func synthXtts(text, lang string, o sayOpts) (string, error) {
	spk := o.XSpeaker
	key := strings.Join([]string{"x1", spk, lang, f3(o.XTemp), f3(o.Rate), text}, "|")
	h := sha1.Sum([]byte(key))
	cacheDir := filepath.Join(piperDir(), "cache")
	os.MkdirAll(cacheDir, 0755)
	out := filepath.Join(cacheDir, "xraw-"+hex.EncodeToString(h[:])+".wav")
	if fileExists(out) {
		return out, nil
	}
	body, _ := json.Marshal(map[string]interface{}{"text": text, "lang": lang, "speaker": spk, "temperature": o.XTemp, "speed": o.Rate})
	c := &http.Client{Timeout: 60 * time.Second}
	resp, err := c.Post(xttsURL+"/tts", "application/json", bytes.NewReader(body))
	if err != nil {
		go ensureXtts()
		return "", fmt.Errorf("xtts niet bereikbaar")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if resp.StatusCode != 200 {
		msg := strings.TrimSpace(string(b))
		var j struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &j) == nil && j.Error != "" {
			msg = j.Error
		}
		setXttsErr(msg)
		return "", fmt.Errorf("xtts %d: %s", resp.StatusCode, msg)
	}
	setXttsErr("")
	if err := os.WriteFile(out+".tmp", b, 0644); err != nil {
		return "", err
	}
	os.Rename(out+".tmp", out)
	return out, nil
}
