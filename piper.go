package main

// Piper: lokale, gratis, offline neurale TTS voor de virtuele DJ.
// De exe zoekt in <map van de exe>/piper naar de piper-binary en stemmodellen
// (*.onnx). /say synthetiseert één stuk tekst; /say2 plakt meerdere stukken in
// verschillende talen (bv. NL-praat + Engelse titel) tot één vloeiende opname.

import (
	"bytes"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

var piperMu sync.Mutex

func piperDir() string         { return filepath.Join(root, "piper") }
func dirExists(p string) bool  { fi, err := os.Stat(p); return err == nil && fi.IsDir() }
func fileExists(p string) bool { fi, err := os.Stat(p); return err == nil && !fi.IsDir() }

func piperBin() string {
	d := piperDir()
	for _, c := range []string{
		filepath.Join(d, "piper.exe"), filepath.Join(d, "piper"),
		filepath.Join(d, "piper", "piper.exe"), filepath.Join(d, "piper", "piper"),
	} {
		if fileExists(c) {
			return c
		}
	}
	return ""
}

func piperVoices() []string {
	out := []string{}
	filepath.Walk(piperDir(), func(p string, fi os.FileInfo, err error) error {
		if err == nil && fi != nil && !fi.IsDir() && strings.HasSuffix(strings.ToLower(fi.Name()), ".onnx") {
			out = append(out, fi.Name())
		}
		return nil
	})
	return out
}

func piperModel(name string) string {
	var found string
	filepath.Walk(piperDir(), func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi == nil || fi.IsDir() {
			return nil
		}
		n := fi.Name()
		if !strings.HasSuffix(strings.ToLower(n), ".onnx") {
			return nil
		}
		if found == "" {
			found = p
		}
		if name != "" && strings.EqualFold(n, filepath.Base(name)) {
			found = p
		}
		return nil
	})
	return found
}

// synthOne synthetiseert één stuk tekst met één stem en cachet het resultaat.
func synthOne(text, voice string, rate float64) (string, error) {
	bin := piperBin()
	model := piperModel(voice)
	if bin == "" || model == "" {
		return "", fmt.Errorf("no piper")
	}
	ls := 1.0
	if rate > 0.3 && rate < 3 {
		ls = 1.0 / rate
	}
	lss := strconv.FormatFloat(ls, 'f', 3, 64)
	h := sha1.Sum([]byte(model + "|" + lss + "|" + text))
	cacheDir := filepath.Join(piperDir(), "cache")
	os.MkdirAll(cacheDir, 0755)
	out := filepath.Join(cacheDir, hex.EncodeToString(h[:])+".wav")
	if fileExists(out) {
		return out, nil
	}
	tmp := out + ".tmp"
	args := []string{"--model", model, "--output_file", tmp, "--length_scale", lss}
	if ed := filepath.Join(piperDir(), "espeak-ng-data"); dirExists(ed) {
		args = append(args, "--espeak_data", ed)
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir = piperDir()
	cmd.Stdin = strings.NewReader(text)
	if err := cmd.Run(); err != nil {
		return "", err
	}
	os.Rename(tmp, out)
	return out, nil
}

func handleVoiceStatus(w http.ResponseWriter, r *http.Request) {
	bin := piperBin()
	voices := piperVoices()
	jsonOut(w, map[string]interface{}{"ok": bin != "" && len(voices) > 0, "bin": bin != "", "voices": voices})
}

func handleSay(w http.ResponseWriter, r *http.Request) {
	text := strings.TrimSpace(r.URL.Query().Get("text"))
	if text == "" {
		http.Error(w, "no text", 400)
		return
	}
	if len(text) > 400 {
		text = text[:400]
	}
	rate, _ := strconv.ParseFloat(r.URL.Query().Get("rate"), 64)
	piperMu.Lock()
	out, err := synthOne(text, r.URL.Query().Get("voice"), rate)
	piperMu.Unlock()
	if err != nil {
		http.Error(w, "piper", 404)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, r, out)
}

type saySeg struct {
	T     string `json:"t"`
	Voice string `json:"voice"`
}

func handleSay2(w http.ResponseWriter, r *http.Request) {
	if piperBin() == "" {
		http.Error(w, "piper not installed", 404)
		return
	}
	var req struct {
		Rate float64  `json:"rate"`
		Segs []saySeg `json:"segs"`
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	if json.Unmarshal(body, &req) != nil || len(req.Segs) == 0 {
		http.Error(w, "bad", 400)
		return
	}
	if req.Rate <= 0 {
		req.Rate = 1
	}
	h := sha1.New()
	fmt.Fprintf(h, "v2|%.3f|", req.Rate)
	for _, s := range req.Segs {
		fmt.Fprintf(h, "%s\x1f%s\x1e", s.Voice, s.T)
	}
	cacheDir := filepath.Join(piperDir(), "cache")
	os.MkdirAll(cacheDir, 0755)
	out := filepath.Join(cacheDir, hex.EncodeToString(h.Sum(nil))+".wav")
	if !fileExists(out) {
		piperMu.Lock()
		err := synthConcat(req.Segs, req.Rate, out)
		piperMu.Unlock()
		if err != nil {
			http.Error(w, "piper failed", 500)
			return
		}
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, r, out)
}

// ---- WAV helpers (PCM 16-bit mono, zoals Piper 'medium' stemmen leveren) ----

type wavData struct {
	sampleRate uint32
	channels   uint16
	bits       uint16
	pcm        []byte
}

func parseWav(b []byte) (*wavData, error) {
	if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, fmt.Errorf("not wav")
	}
	w := &wavData{}
	i := 12
	for i+8 <= len(b) {
		id := string(b[i : i+4])
		sz := int(binary.LittleEndian.Uint32(b[i+4 : i+8]))
		body := i + 8
		if body+sz > len(b) {
			sz = len(b) - body
		}
		if id == "fmt " && sz >= 16 {
			w.channels = binary.LittleEndian.Uint16(b[body+2 : body+4])
			w.sampleRate = binary.LittleEndian.Uint32(b[body+4 : body+8])
			w.bits = binary.LittleEndian.Uint16(b[body+14 : body+16])
		} else if id == "data" {
			w.pcm = b[body : body+sz]
		}
		i = body + sz
		if sz%2 == 1 {
			i++
		}
	}
	if w.pcm == nil {
		return nil, fmt.Errorf("no data chunk")
	}
	return w, nil
}

func buildWav(sampleRate uint32, channels, bits uint16, pcm []byte) []byte {
	var buf bytes.Buffer
	byteRate := sampleRate * uint32(channels) * uint32(bits) / 8
	blockAlign := channels * bits / 8
	buf.WriteString("RIFF")
	binary.Write(&buf, binary.LittleEndian, uint32(36+len(pcm)))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	binary.Write(&buf, binary.LittleEndian, uint32(16))
	binary.Write(&buf, binary.LittleEndian, uint16(1))
	binary.Write(&buf, binary.LittleEndian, channels)
	binary.Write(&buf, binary.LittleEndian, sampleRate)
	binary.Write(&buf, binary.LittleEndian, byteRate)
	binary.Write(&buf, binary.LittleEndian, blockAlign)
	binary.Write(&buf, binary.LittleEndian, bits)
	buf.WriteString("data")
	binary.Write(&buf, binary.LittleEndian, uint32(len(pcm)))
	buf.Write(pcm)
	return buf.Bytes()
}

func abs16(v int16) int {
	if v < 0 {
		return int(-v)
	}
	return int(v)
}

func trimSilence16(pcm []byte, sr uint32) []byte {
	n := len(pcm) / 2
	if n == 0 {
		return pcm
	}
	const thr = 350
	first, last := 0, n-1
	for first < n && abs16(int16(binary.LittleEndian.Uint16(pcm[first*2:]))) <= thr {
		first++
	}
	for last > first && abs16(int16(binary.LittleEndian.Uint16(pcm[last*2:]))) <= thr {
		last--
	}
	if first >= last {
		return nil
	}
	margin := int(0.03 * float64(sr))
	first -= margin
	if first < 0 {
		first = 0
	}
	last += margin
	if last > n-1 {
		last = n - 1
	}
	return pcm[first*2 : (last+1)*2]
}

func synthConcat(segs []saySeg, rate float64, out string) error {
	var sr uint32 = 22050
	var ch uint16 = 1
	var bits uint16 = 16
	var all []byte
	for _, s := range segs {
		txt := strings.TrimSpace(s.T)
		if txt == "" {
			continue
		}
		wavPath, err := synthOne(txt, s.Voice, rate)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(wavPath)
		if err != nil {
			return err
		}
		wd, err := parseWav(b)
		if err != nil {
			return err
		}
		sr, ch, bits = wd.sampleRate, wd.channels, wd.bits
		pcm := wd.pcm
		if bits == 16 && ch == 1 {
			pcm = trimSilence16(pcm, sr)
		}
		if len(all) > 0 {
			all = append(all, make([]byte, int(0.06*float64(sr))*int(ch)*int(bits)/8)...)
		}
		all = append(all, pcm...)
	}
	if len(all) == 0 {
		return fmt.Errorf("empty")
	}
	return os.WriteFile(out, buildWav(sr, ch, bits, all), 0644)
}
