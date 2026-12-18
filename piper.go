package main

// Piper: lokale, gratis, offline neurale TTS voor de virtuele DJ.
// De exe zoekt in <map van de exe>/piper naar de piper-binary en stemmodellen
// (*.onnx + *.onnx.json). Eén endpoint (/say2) synthetiseert een of meer
// stukken tekst (bv. NL-praat + Engelse titel) tot één opname en bewerkt die
// na (normaliseren, radio-klank, galm) zodat de stem minder kaal klinkt.

import (
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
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

// ---- stemmodellen + hun eigen (afgestemde) instellingen ----

type voiceInfo struct {
	Name        string  `json:"name"`
	Lang        string  `json:"lang"`
	Quality     string  `json:"quality"`
	Speakers    int     `json:"speakers"`
	SampleRate  int     `json:"sampleRate"`
	LengthScale float64 `json:"lengthScale"`
	NoiseScale  float64 `json:"noiseScale"`
	NoiseW      float64 `json:"noiseW"`
	path        string
}

type voiceJSON struct {
	Audio struct {
		SampleRate int    `json:"sample_rate"`
		Quality    string `json:"quality"`
	} `json:"audio"`
	Espeak struct {
		Voice string `json:"voice"`
	} `json:"espeak"`
	Language struct {
		Code string `json:"code"`
	} `json:"language"`
	Inference struct {
		NoiseScale  float64 `json:"noise_scale"`
		LengthScale float64 `json:"length_scale"`
		NoiseW      float64 `json:"noise_w"`
	} `json:"inference"`
	NumSpeakers int `json:"num_speakers"`
}

func loadVoice(p string) voiceInfo {
	v := voiceInfo{Name: filepath.Base(p), path: p, Speakers: 1, SampleRate: 22050,
		LengthScale: 1, NoiseScale: 0.667, NoiseW: 0.8}
	b, err := os.ReadFile(p + ".json")
	if err != nil {
		b, err = os.ReadFile(strings.TrimSuffix(p, filepath.Ext(p)) + ".json")
	}
	if err == nil {
		var j voiceJSON
		if json.Unmarshal(b, &j) == nil {
			if j.Audio.SampleRate > 0 {
				v.SampleRate = j.Audio.SampleRate
			}
			v.Quality = j.Audio.Quality
			v.Lang = j.Language.Code
			if v.Lang == "" {
				v.Lang = j.Espeak.Voice
			}
			if j.Inference.LengthScale > 0 {
				v.LengthScale = j.Inference.LengthScale
			}
			if j.Inference.NoiseScale > 0 {
				v.NoiseScale = j.Inference.NoiseScale
			}
			if j.Inference.NoiseW > 0 {
				v.NoiseW = j.Inference.NoiseW
			}
			if j.NumSpeakers > 1 {
				v.Speakers = j.NumSpeakers
			}
		}
	}
	if v.Lang == "" { // val terug op de bestandsnaam: nl_BE-nathalie-medium.onnx
		v.Lang = strings.SplitN(v.Name, "-", 2)[0]
	}
	if v.Quality == "" {
		parts := strings.Split(strings.TrimSuffix(v.Name, ".onnx"), "-")
		v.Quality = parts[len(parts)-1]
	}
	return v
}

func piperVoiceList() []voiceInfo {
	out := []voiceInfo{}
	filepath.Walk(piperDir(), func(p string, fi os.FileInfo, err error) error {
		if err == nil && fi != nil && !fi.IsDir() && strings.HasSuffix(strings.ToLower(fi.Name()), ".onnx") {
			out = append(out, loadVoice(p))
		}
		return nil
	})
	return out
}

func findVoice(name string) (voiceInfo, bool) {
	list := piperVoiceList()
	if len(list) == 0 {
		return voiceInfo{}, false
	}
	for _, v := range list {
		if name != "" && strings.EqualFold(v.Name, filepath.Base(name)) {
			return v, true
		}
	}
	return list[0], true
}

// ---- instellingen per opname ----

type sayOpts struct {
	Rate     float64  `json:"rate"`     // 1 = tempo van de stem zelf; >1 sneller
	Noise    float64  `json:"noise"`    // intonatie-variatie (0 = stem-standaard)
	NoiseW   float64  `json:"noiseW"`   // ritme-variatie (0 = stem-standaard)
	Pause    float64  `json:"pause"`    // stilte tussen zinnen in seconden
	Speaker  int      `json:"speaker"`  // spreker bij meersprekermodellen
	Fx       string   `json:"fx"`       // "", "radio", "galm", "arena"
	Engine   string   `json:"engine"`   // "piper" (standaard) of "xtts"
	XSpeaker string   `json:"xspeaker"` // XTTS: ingebouwde stem of "eigen:<bestand>.wav"
	XTemp    float64  `json:"xtemp"`    // XTTS: expressie (temperature)
	Segs     []saySeg `json:"segs"`
}

type saySeg struct {
	T     string `json:"t"`
	Voice string `json:"voice"`
	Lang  string `json:"lang"` // "nl" / "en" (gebruikt door XTTS)
}

func (o *sayOpts) clamp() {
	if o.Rate < 0.5 || o.Rate > 2 {
		o.Rate = 1
	}
	if o.Noise < 0 || o.Noise > 1.5 {
		o.Noise = 0
	}
	if o.NoiseW < 0 || o.NoiseW > 1.5 {
		o.NoiseW = 0
	}
	if o.Pause < 0 || o.Pause > 1.5 {
		o.Pause = 0.25
	}
	if o.Speaker < 0 {
		o.Speaker = 0
	}
	if o.XTemp < 0.1 || o.XTemp > 1.2 {
		o.XTemp = 0.75
	}
	if o.Engine != "xtts" {
		o.Engine = "piper"
	}
}

func f3(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }

// synthOne synthetiseert één stuk tekst met één stem en cachet het ruwe resultaat.
func synthOne(text string, v voiceInfo, o sayOpts) (string, error) {
	bin := piperBin()
	if bin == "" || v.path == "" {
		return "", fmt.Errorf("no piper")
	}
	// Het tempo schaalt de EIGEN afgestemde lengte van de stem (niet overschrijven).
	ls := v.LengthScale / o.Rate
	ns, nw := v.NoiseScale, v.NoiseW
	if o.Noise > 0 {
		ns = o.Noise
	}
	if o.NoiseW > 0 {
		nw = o.NoiseW
	}
	spk := 0
	if v.Speakers > 1 && o.Speaker < v.Speakers {
		spk = o.Speaker
	}
	key := strings.Join([]string{"v3", v.path, f3(ls), f3(ns), f3(nw), f3(o.Pause), strconv.Itoa(spk), text}, "|")
	h := sha1.Sum([]byte(key))
	cacheDir := filepath.Join(piperDir(), "cache")
	os.MkdirAll(cacheDir, 0755)
	out := filepath.Join(cacheDir, "raw-"+hex.EncodeToString(h[:])+".wav")
	if fileExists(out) {
		return out, nil
	}
	tmp := out + ".tmp"
	args := []string{"--model", v.path, "--output_file", tmp,
		"--length_scale", f3(ls), "--noise_scale", f3(ns), "--noise_w", f3(nw),
		"--sentence_silence", f3(o.Pause)}
	if v.Speakers > 1 {
		args = append(args, "--speaker", strconv.Itoa(spk))
	}
	if cfg := safeConfig(v); cfg != "" {
		args = append(args, "--config", cfg)
	}
	if ed := filepath.Join(piperDir(), "espeak-ng-data"); dirExists(ed) {
		args = append(args, "--espeak_data", ed)
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir = piperDir()
	cmd.Stdin = strings.NewReader(text)
	if err := cmd.Run(); err != nil {
		os.Remove(tmp)
		return "", err
	}
	os.Rename(tmp, out)
	return out, nil
}

// safeConfig: nieuwere stembestanden (piper1) bevatten fonemen van meerdere tekens
// (bv. "aɪ") in phoneme_id_map. De klassieke piper.exe crasht daarop ("Phonemes must
// be one codepoint"). Die sleutels gebruikt hij toch niet, dus we schrijven een
// opgeschoonde kopie in de cache en geven die mee met --config.
func safeConfig(v voiceInfo) string {
	src := v.path + ".json"
	b, err := os.ReadFile(src)
	if err != nil {
		return ""
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(b, &raw) != nil {
		return ""
	}
	var idmap map[string]json.RawMessage
	if json.Unmarshal(raw["phoneme_id_map"], &idmap) != nil {
		return ""
	}
	bad := false
	for k := range idmap {
		if len([]rune(k)) > 1 {
			delete(idmap, k)
			bad = true
		}
	}
	if !bad {
		return ""
	}
	h := sha1.Sum(b)
	dst := filepath.Join(piperDir(), "cache", "cfg-"+hex.EncodeToString(h[:8])+".json")
	if fileExists(dst) {
		return dst
	}
	nm, _ := json.Marshal(idmap)
	raw["phoneme_id_map"] = nm
	out, err := json.Marshal(raw)
	if err != nil {
		return ""
	}
	os.MkdirAll(filepath.Dir(dst), 0755)
	if os.WriteFile(dst, out, 0644) != nil {
		return ""
	}
	return dst
}

func handleVoiceStatus(w http.ResponseWriter, r *http.Request) {
	bin := piperBin()
	list := piperVoiceList()
	names := make([]string, 0, len(list))
	for _, v := range list {
		names = append(names, v.Name)
	}
	jsonOut(w, map[string]interface{}{"ok": bin != "" && len(list) > 0, "bin": bin != "", "voices": names, "info": list})
}

// /say?text=... blijft bestaan voor eenvoudige aanroepen; gebruikt standaardinstellingen.
func handleSay(w http.ResponseWriter, r *http.Request) {
	text := strings.TrimSpace(r.URL.Query().Get("text"))
	if text == "" {
		http.Error(w, "no text", 400)
		return
	}
	rate, _ := strconv.ParseFloat(r.URL.Query().Get("rate"), 64)
	o := sayOpts{Rate: rate, Pause: 0.25, Fx: r.URL.Query().Get("fx"),
		Segs: []saySeg{{T: text, Voice: r.URL.Query().Get("voice")}}}
	serveSay(w, r, o)
}

func handleSay2(w http.ResponseWriter, r *http.Request) {
	var o sayOpts
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	if json.Unmarshal(body, &o) != nil || len(o.Segs) == 0 {
		http.Error(w, "bad", 400)
		return
	}
	serveSay(w, r, o)
}

func serveSay(w http.ResponseWriter, r *http.Request, o sayOpts) {
	o.clamp()
	if o.Engine == "piper" && piperBin() == "" {
		http.Error(w, "piper not installed", 404)
		return
	}
	total := 0
	for i := range o.Segs {
		if len(o.Segs[i].T) > 400 {
			o.Segs[i].T = o.Segs[i].T[:400]
		}
		total += len(o.Segs[i].T)
	}
	if total == 0 {
		http.Error(w, "no text", 400)
		return
	}
	h := sha1.New()
	fmt.Fprintf(h, "v4|%s|%s|%.3f|%.3f|%.3f|%.3f|%.3f|%d|%s|", o.Engine, o.XSpeaker, o.XTemp, o.Rate, o.Noise, o.NoiseW, o.Pause, o.Speaker, o.Fx)
	for _, s := range o.Segs {
		fmt.Fprintf(h, "%s\x1f%s\x1f%s\x1e", s.Voice, s.Lang, s.T)
	}
	cacheDir := filepath.Join(piperDir(), "cache")
	os.MkdirAll(cacheDir, 0755)
	out := filepath.Join(cacheDir, hex.EncodeToString(h.Sum(nil))+".wav")
	if !fileExists(out) {
		piperMu.Lock()
		err := synthConcat(o, out)
		piperMu.Unlock()
		if err != nil {
			http.Error(w, "piper failed: "+err.Error(), 500)
			return
		}
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, r, out)
}

// /dj-cache-clear: verwijdert alle gecachete opnames (na het wisselen van stemmen e.d.).
func handleVoiceCacheClear(w http.ResponseWriter, r *http.Request) {
	n := 0
	files, _ := filepath.Glob(filepath.Join(piperDir(), "cache", "*.wav"))
	for _, f := range files {
		if os.Remove(f) == nil {
			n++
		}
	}
	jsonOut(w, map[string]interface{}{"ok": true, "removed": n})
}

// pruneVoiceCache houdt de stem-cache klein: opnames ouder dan 30 dagen gaan weg,
// en is het daarna nog meer dan 150 MB, dan de oudste eerst tot er 100 MB over is.
// Weggegooide zinnen worden gewoon opnieuw ingesproken als ze nog eens nodig zijn.
func pruneVoiceCache() (removed int, freed int64) {
	files, _ := filepath.Glob(filepath.Join(piperDir(), "cache", "*.wav"))
	type fe struct {
		p  string
		sz int64
		t  time.Time
	}
	var all []fe
	var total int64
	old := time.Now().AddDate(0, 0, -30)
	for _, f := range files {
		fi, err := os.Stat(f)
		if err != nil {
			continue
		}
		if fi.ModTime().Before(old) {
			if os.Remove(f) == nil {
				removed++
				freed += fi.Size()
			}
			continue
		}
		all = append(all, fe{f, fi.Size(), fi.ModTime()})
		total += fi.Size()
	}
	if total > 150<<20 {
		sort.Slice(all, func(i, j int) bool { return all[i].t.Before(all[j].t) })
		for _, f := range all {
			if total <= 100<<20 {
				break
			}
			if os.Remove(f.p) == nil {
				removed++
				freed += f.sz
				total -= f.sz
			}
		}
	}
	return
}

// ---- WAV helpers ----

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

func buildWav16(sampleRate uint32, samples []float64) []byte {
	pcm := make([]byte, len(samples)*2)
	for i, s := range samples {
		if s > 1 {
			s = 1
		} else if s < -1 {
			s = -1
		}
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(int16(math.Round(s*32767))))
	}
	hdr := make([]byte, 44)
	copy(hdr[0:], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:], uint32(36+len(pcm)))
	copy(hdr[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(hdr[16:], 16)
	binary.LittleEndian.PutUint16(hdr[20:], 1)
	binary.LittleEndian.PutUint16(hdr[22:], 1)
	binary.LittleEndian.PutUint32(hdr[24:], sampleRate)
	binary.LittleEndian.PutUint32(hdr[28:], sampleRate*2)
	binary.LittleEndian.PutUint16(hdr[32:], 2)
	binary.LittleEndian.PutUint16(hdr[34:], 16)
	copy(hdr[36:], "data")
	binary.LittleEndian.PutUint32(hdr[40:], uint32(len(pcm)))
	return append(hdr, pcm...)
}

// toMonoFloat zet 16-bit PCM (mono of stereo) om naar float-samples in [-1,1].
func toMonoFloat(w *wavData) []float64 {
	if w.bits != 16 || w.channels == 0 {
		return nil
	}
	ch := int(w.channels)
	n := len(w.pcm) / 2 / ch
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		var s float64
		for c := 0; c < ch; c++ {
			s += float64(int16(binary.LittleEndian.Uint16(w.pcm[(i*ch+c)*2:])))
		}
		out[i] = s / float64(ch) / 32768
	}
	return out
}

// resample (lineair) — alleen nodig als NL- en EN-stem een andere samplerate hebben.
func resample(x []float64, from, to int) []float64 {
	if from == to || from <= 0 || to <= 0 || len(x) == 0 {
		return x
	}
	n := int(float64(len(x)) * float64(to) / float64(from))
	out := make([]float64, n)
	for i := range out {
		p := float64(i) * float64(from) / float64(to)
		j := int(p)
		f := p - float64(j)
		a := x[min(j, len(x)-1)]
		b := x[min(j+1, len(x)-1)]
		out[i] = a + (b-a)*f
	}
	return out
}

func trimSilenceF(x []float64, sr int) []float64 {
	const thr = 0.011
	first, last := 0, len(x)-1
	for first < len(x) && math.Abs(x[first]) <= thr {
		first++
	}
	for last > first && math.Abs(x[last]) <= thr {
		last--
	}
	if first >= last {
		return nil
	}
	margin := int(0.03 * float64(sr))
	first = max(0, first-margin)
	last = min(len(x)-1, last+margin)
	return x[first : last+1]
}

func synthConcat(o sayOpts, out string) error {
	sr := 0
	var all []float64
	for _, s := range o.Segs {
		txt := strings.TrimSpace(s.T)
		if txt == "" {
			continue
		}
		var wavPath string
		var err error
		if o.Engine == "xtts" {
			lang := s.Lang
			if lang != "en" {
				lang = "nl"
			}
			wavPath, err = synthXtts(txt, lang, o)
		} else {
			v, ok := findVoice(s.Voice)
			if !ok {
				return fmt.Errorf("geen stem")
			}
			wavPath, err = synthOne(txt, v, o)
		}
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
		x := toMonoFloat(wd)
		if x == nil {
			return fmt.Errorf("onbekend wav-formaat")
		}
		if sr == 0 {
			sr = int(wd.sampleRate)
		}
		x = resample(x, int(wd.sampleRate), sr)
		x = trimSilenceF(x, sr)
		if len(all) > 0 && len(x) > 0 {
			all = append(all, make([]float64, int(0.07*float64(sr)))...)
		}
		all = append(all, x...)
	}
	if len(all) == 0 {
		return fmt.Errorf("empty")
	}
	all = voiceFx(all, sr, o.Fx)
	return os.WriteFile(out, buildWav16(uint32(sr), all), 0644)
}

// ---- nabewerking: maakt de kale Piper-stem voller en "DJ-achtiger" ----

type biquad struct{ b0, b1, b2, a1, a2, z1, z2 float64 }

func (f *biquad) run(x float64) float64 {
	y := f.b0*x + f.z1
	f.z1 = f.b1*x - f.a1*y + f.z2
	f.z2 = f.b2*x - f.a2*y
	return y
}

// RBJ-cookbook filters
func newHighpass(sr, f0, q float64) *biquad {
	w := 2 * math.Pi * f0 / sr
	c, s := math.Cos(w), math.Sin(w)
	a := s / (2 * q)
	a0 := 1 + a
	return &biquad{b0: (1 + c) / 2 / a0, b1: -(1 + c) / a0, b2: (1 + c) / 2 / a0, a1: -2 * c / a0, a2: (1 - a) / a0}
}

func newPeak(sr, f0, q, gainDb float64) *biquad {
	A := math.Pow(10, gainDb/40)
	w := 2 * math.Pi * f0 / sr
	c, s := math.Cos(w), math.Sin(w)
	a := s / (2 * q)
	a0 := 1 + a/A
	return &biquad{b0: (1 + a*A) / a0, b1: -2 * c / a0, b2: (1 - a*A) / a0, a1: -2 * c / a0, a2: (1 - a/A) / a0}
}

func newLowShelf(sr, f0, gainDb float64) *biquad {
	A := math.Pow(10, gainDb/40)
	w := 2 * math.Pi * f0 / sr
	c, s := math.Cos(w), math.Sin(w)
	a := s / 2 * math.Sqrt2
	sa := 2 * math.Sqrt(A) * a
	a0 := (A + 1) + (A-1)*c + sa
	return &biquad{
		b0: A * ((A + 1) - (A-1)*c + sa) / a0,
		b1: 2 * A * ((A - 1) - (A+1)*c) / a0,
		b2: A * ((A + 1) - (A-1)*c - sa) / a0,
		a1: -2 * ((A - 1) + (A+1)*c) / a0,
		a2: ((A + 1) + (A-1)*c - sa) / a0,
	}
}

func rms(x []float64) float64 {
	var s float64
	for _, v := range x {
		s += v * v
	}
	if len(x) == 0 {
		return 0
	}
	return math.Sqrt(s / float64(len(x)))
}

// compress: eenvoudige feed-forward compressor (drempel in dBFS, ratio).
func compress(x []float64, sr int, threshDb, ratio, attackMs, releaseMs float64) {
	att := math.Exp(-1 / (attackMs / 1000 * float64(sr)))
	rel := math.Exp(-1 / (releaseMs / 1000 * float64(sr)))
	env := 0.0
	for i, v := range x {
		a := math.Abs(v)
		if a > env {
			env = att*env + (1-att)*a
		} else {
			env = rel*env + (1-rel)*a
		}
		db := 20 * math.Log10(env+1e-9)
		if db > threshDb {
			gainDb := (threshDb + (db-threshDb)/ratio) - db
			x[i] = v * math.Pow(10, gainDb/20)
		}
	}
}

// reverb: klein Schroeder/Freeverb-achtig netwerk (4 combs + 2 allpass), mono.
func reverb(x []float64, sr int, room, damp, wet float64) []float64 {
	scale := float64(sr) / 44100
	combLens := []int{1116, 1188, 1277, 1356}
	apLens := []int{556, 441}
	tail := int(1.2 * room * float64(sr))
	n := len(x) + tail
	in := make([]float64, n)
	copy(in, x)
	out := make([]float64, n)
	for _, cl := range combLens {
		L := max(1, int(float64(cl)*scale))
		buf := make([]float64, L)
		idx, store := 0, 0.0
		fb := 0.70 + 0.28*room
		for i := 0; i < n; i++ {
			y := buf[idx]
			store = y*(1-damp) + store*damp
			buf[idx] = in[i] + store*fb
			idx = (idx + 1) % L
			out[i] += y
		}
	}
	for _, al := range apLens {
		L := max(1, int(float64(al)*scale))
		buf := make([]float64, L)
		idx := 0
		for i := 0; i < n; i++ {
			b := buf[idx]
			y := -out[i] + b
			buf[idx] = out[i] + b*0.5
			idx = (idx + 1) % L
			out[i] = y
		}
	}
	res := make([]float64, n)
	for i := 0; i < n; i++ {
		res[i] = in[i] + out[i]*wet*0.25
	}
	return res
}

func normalize(x []float64, targetRms, peakCeil float64) {
	r := rms(x)
	if r < 1e-6 {
		return
	}
	g := targetRms / r
	var pk float64
	for _, v := range x {
		pk = math.Max(pk, math.Abs(v))
	}
	if pk*g > peakCeil {
		g = peakCeil / pk
	}
	for i := range x {
		x[i] *= g
	}
}

func voiceFx(x []float64, sr int, fx string) []float64 {
	fs := float64(sr)
	// Altijd: rommel onder de 80 Hz eruit + volume gelijktrekken.
	hp := newHighpass(fs, 80, 0.707)
	for i := range x {
		x[i] = hp.run(x[i])
	}
	if fx == "radio" || fx == "galm" || fx == "arena" {
		// Radio-DJ: wat warmte, aanwezigheid rond 3 kHz, minder "neusklank" rond 900 Hz,
		// daarna stevig comprimeren zodat de stem boven de muziek uitkomt.
		ls := newLowShelf(fs, 160, 2.5)
		nose := newPeak(fs, 900, 1.2, -2)
		pres := newPeak(fs, math.Min(3200, fs*0.4), 0.9, 3.5)
		for i := range x {
			x[i] = pres.run(nose.run(ls.run(x[i])))
		}
		normalize(x, 0.12, 0.95)
		compress(x, sr, -20, 3.5, 4, 120)
	}
	switch fx {
	case "galm":
		x = reverb(x, sr, 0.35, 0.45, 0.55)
	case "arena":
		x = reverb(x, sr, 0.75, 0.35, 0.9)
	}
	normalize(x, 0.16, 0.97)
	// korte fade in/uit tegen klikjes
	f := min(len(x)/2, int(0.008*fs))
	for i := 0; i < f; i++ {
		g := float64(i) / float64(f)
		x[i] *= g
		x[len(x)-1-i] *= g
	}
	return x
}
