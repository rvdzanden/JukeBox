package main

// Meezingtekst automatisch gelijkzetten met spraakherkenning.
//
// Het systeemgeluid (dezelfde opname als voor de beat) gaat ook in een ringbuffer van
// 45 s in spraakkwaliteit (16 kHz mono). Na ±30 s zang stuurt de speler de tekstregels
// en de afspeelpositie; wij laten Whisper (in de XTTS-server, op de videokaart) het
// laatste halve minuut uitschrijven met tijden per woord, zoeken de herkende woorden
// terug in de tekstregels en geven het verschil (echt gezongen − tijd in de tekst) terug.
// Alleen bij overeenstemming tussen meerdere regels; anders niets.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

const ringSR = 16000
const ringSec = 45

type audioRing struct {
	mu     sync.Mutex
	buf    []float32
	w      int // schrijfpositie
	filled int
	lastAt time.Time // tijdstip van het laatste sample
	// resampler
	acc   float64
	cnt   int
	phase float64
}

var ring = &audioRing{buf: make([]float32, ringSR*ringSec)}

// ringPush: mono samples op de oorspronkelijke frequentie naar 16 kHz (gemiddelde per
// uitvoer-sample = simpel laagdoorlaatfilter), achter in de ring.
func ringPush(mono []float32, sr float64, now time.Time) {
	if sr <= 0 {
		return
	}
	step := float64(ringSR) / sr
	ring.mu.Lock()
	for _, v := range mono {
		ring.acc += float64(v)
		ring.cnt++
		ring.phase += step
		if ring.phase >= 1 {
			ring.phase -= 1
			ring.buf[ring.w] = float32(ring.acc / float64(ring.cnt))
			ring.w = (ring.w + 1) % len(ring.buf)
			if ring.filled < len(ring.buf) {
				ring.filled++
			}
			ring.acc, ring.cnt = 0, 0
		}
	}
	ring.lastAt = now
	ring.mu.Unlock()
}

// ringSnapshot: de laatste sec seconden, plus het tijdstip van het laatste sample.
func ringSnapshot(sec float64) ([]float32, time.Time) {
	ring.mu.Lock()
	defer ring.mu.Unlock()
	n := int(sec * ringSR)
	if n > ring.filled {
		n = ring.filled
	}
	out := make([]float32, n)
	start := (ring.w - n + len(ring.buf)) % len(ring.buf)
	for i := 0; i < n; i++ {
		out[i] = ring.buf[(start+i)%len(ring.buf)]
	}
	return out, ring.lastAt
}

func pcmWav16(x []float32) []byte {
	var b bytes.Buffer
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+len(x)*2))
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(ringSR), uint32(ringSR * 2), uint16(2), uint16(16)} {
		binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(len(x)*2))
	// normaliseren: muziek staat vaak zacht in het systeemvolume
	var pk float32
	for _, v := range x {
		if a := float32(math.Abs(float64(v))); a > pk {
			pk = a
		}
	}
	g := float32(1)
	if pk > 0.001 {
		g = 0.9 / pk
	}
	for _, v := range x {
		s := v * g
		if s > 1 {
			s = 1
		} else if s < -1 {
			s = -1
		}
		binary.Write(&b, binary.LittleEndian, int16(s*32767))
	}
	return b.Bytes()
}

type sttWord struct {
	W string  `json:"w"`
	S float64 `json:"s"`
	E float64 `json:"e"`
	P float64 `json:"p"`
}

type lyrLine struct {
	T float64 `json:"t"`
	X string  `json:"x"`
}

func normTok(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch r {
		case 'à', 'á', 'â', 'ä':
			r = 'a'
		case 'è', 'é', 'ê', 'ë':
			r = 'e'
		case 'ì', 'í', 'î', 'ï':
			r = 'i'
		case 'ò', 'ó', 'ô', 'ö':
			r = 'o'
		case 'ù', 'ú', 'û', 'ü':
			r = 'u'
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func tokens(s string) []string {
	out := []string{}
	for _, f := range strings.Fields(s) {
		if t := normTok(f); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// tokEq: gelijk, of bijna (één letter verschil bij woorden vanaf 4 letters) — Whisper
// schrijft zang niet altijd letterlijk zoals de tekst.
func tokEq(a, b string) bool {
	if a == b {
		return true
	}
	if len(a) < 4 || len(b) < 4 {
		return false
	}
	if d := len(a) - len(b); d > 1 || d < -1 {
		return false
	}
	// eenvoudige afstand: aantal posities dat verschilt (met één invoeging/weglating)
	i, j, diff := 0, 0, 0
	for i < len(a) && j < len(b) {
		if a[i] == b[j] {
			i++
			j++
			continue
		}
		diff++
		if diff > 1 {
			return false
		}
		if len(a) > len(b) {
			i++
		} else if len(b) > len(a) {
			j++
		} else {
			i++
			j++
		}
	}
	return diff+(len(a)-i)+(len(b)-j) <= 1
}

type alignResult struct {
	OK      bool    `json:"ok"`
	Offset  int     `json:"offset"` // ms: echt gezongen − tijd in de tekst
	Matches int     `json:"matches"`
	Tried   int     `json:"tried"`
	Words   int     `json:"words"`
	Lang    string  `json:"lang,omitempty"`
	Reason  string  `json:"reason,omitempty"`
	Spread  float64 `json:"spread,omitempty"`
}

// alignLyrics: per tekstregel de beste plek in de herkende woorden; daarna de verschuiving
// waar de meeste regels het over eens zijn.
func alignLyrics(lines []lyrLine, words []sttWord, t0 float64) alignResult {
	wt := make([]string, len(words))
	for i, w := range words {
		wt[i] = normTok(w.W)
	}
	type cand struct{ off, score float64 }
	var cands []cand
	tried := 0
	winEnd := t0 + words[len(words)-1].E + 2
	for li, ln := range lines {
		all := tokens(ln.X)
		if len(all) < 3 || ln.T < t0-6 || ln.T > winEnd {
			continue
		}
		tried++
		lt := all
		if len(lt) > 8 {
			lt = lt[:8]
		}
		// geschatte duur per woord in deze regel (voor woorden die niet de eerste zijn)
		tok := 0.32
		if li+1 < len(lines) {
			if g := (lines[li+1].T - ln.T) / float64(len(all)+1); g > 0 {
				tok = math.Max(0.18, math.Min(0.45, g))
			}
		}
		best := cand{}
		for j := range wt {
			// beginnen bij één van de eerste vier woorden van de regel: bij zang verstaat
			// Whisper het begin van een regel vaak net anders
			for k := 0; k < 4 && k < len(lt); k++ {
				if !tokEq(wt[j], lt[k]) {
					continue
				}
				est := []float64{t0 + words[j].S - float64(k)*tok}
				m, wj := 1, j+1
				for i := k + 1; i < len(lt); i++ {
					for x := wj; x < len(wt) && x <= j+len(lt)+3; x++ {
						if tokEq(wt[x], lt[i]) {
							m++
							wj = x + 1
							est = append(est, t0+words[x].S-float64(i)*tok)
							break
						}
					}
				}
				sc := float64(m) / float64(len(lt)-k) * (1 - 0.07*float64(k))
				if m >= 3 && sc >= 0.45 && sc > best.score {
					sort.Float64s(est)
					best = cand{off: est[len(est)/2] - ln.T, score: sc}
				}
			}
		}
		if best.score > 0 && math.Abs(best.off) <= 9 {
			cands = append(cands, best)
		}
	}
	res := alignResult{Tried: tried, Words: len(words)}
	if len(cands) == 0 {
		res.Reason = "geen tekstregels herkend in het geluid"
		return res
	}
	// grootste groep regels die het binnen ±0,6 s eens zijn
	const tol = 0.6
	bestN, bestI := 0, 0
	for i := range cands {
		n := 0
		for j := range cands {
			if math.Abs(cands[j].off-cands[i].off) <= tol {
				n++
			}
		}
		if n > bestN {
			bestN, bestI = n, i
		}
	}
	var in []float64
	for _, c := range cands {
		if math.Abs(c.off-cands[bestI].off) <= tol {
			in = append(in, c.off)
		}
	}
	sort.Float64s(in)
	med := in[len(in)/2]
	if len(in)%2 == 0 {
		med = (in[len(in)/2-1] + in[len(in)/2]) / 2
	}
	res.Matches = len(in)
	res.Spread = math.Round((in[len(in)-1]-in[0])*100) / 100
	if len(in) < 2 { // minstens twee regels die het eens zijn, anders liever niets
		res.Reason = fmt.Sprintf("te weinig zekerheid (%d van %d regels)", len(in), tried)
		return res
	}
	res.OK = true
	res.Offset = int(math.Round(med * 1000))
	return res
}

func registerLyricSync(mux *http.ServeMux) {
	mux.HandleFunc("/lyrics/align", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !isAdmin(r) {
			http.Error(w, "forbidden", 403)
			return
		}
		var in struct {
			Lines []lyrLine `json:"lines"`
			Pos   float64   `json:"pos"` // afspeelpositie (s) op servertijd At
			At    int64     `json:"at"`  // servertijd in ms
			Lang  string    `json:"lang"`
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<18))
		if json.Unmarshal(b, &in) != nil || len(in.Lines) == 0 {
			http.Error(w, "ongeldig", 400)
			return
		}
		const sec = 30.0
		pcm, last := ringSnapshot(sec)
		if len(pcm) < int(20*ringSR) || time.Since(last) > 2*time.Second {
			jsonOut(w, alignResult{Reason: "geen systeemgeluid (zet de audio-bron op systeem-audio)"})
			return
		}
		var rms float64
		for _, v := range pcm {
			rms += float64(v) * float64(v)
		}
		if math.Sqrt(rms/float64(len(pcm))) < 0.002 {
			jsonOut(w, alignResult{Reason: "het is te stil"})
			return
		}
		// afspeelpositie bij het eerste sample van het fragment
		end := in.Pos + float64(last.UnixMilli()-in.At)/1000
		t0 := end - float64(len(pcm))/ringSR
		h, err := xttsGetHealth(800 * time.Millisecond)
		if err != nil || h == nil || !h.OK {
			go ensureXtts()
			jsonOut(w, alignResult{Reason: "spraakherkenning start nog op"})
			return
		}
		if h.Whisper == nil {
			jsonOut(w, alignResult{Reason: "de stemserver is nog de oude versie: sluit de jukebox helemaal af en start hem opnieuw"})
			return
		}
		if !*h.Whisper {
			jsonOut(w, alignResult{Reason: "Whisper is niet geïnstalleerd (xtts\\installeer-whisper.bat)"})
			return
		}
		c := &http.Client{Timeout: 60 * time.Second}
		u := xttsURL + "/stt"
		if in.Lang != "" {
			u += "?lang=" + in.Lang
		}
		resp, err := c.Post(u, "audio/wav", bytes.NewReader(pcmWav16(pcm)))
		if err != nil {
			jsonOut(w, alignResult{Reason: "spraakherkenning niet bereikbaar"})
			return
		}
		defer resp.Body.Close()
		var st struct {
			Words []sttWord `json:"words"`
			Lang  string    `json:"lang"`
			Error string    `json:"error"`
		}
		json.NewDecoder(resp.Body).Decode(&st)
		if st.Error != "" {
			jsonOut(w, alignResult{Reason: st.Error})
			return
		}
		if len(st.Words) < 4 {
			jsonOut(w, alignResult{Reason: "geen zang herkend", Words: len(st.Words), Lang: st.Lang})
			return
		}
		res := alignLyrics(in.Lines, st.Words, t0)
		res.Lang = st.Lang
		jsonOut(w, res)
	})
}
