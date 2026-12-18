package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// woorden zoals Whisper ze geeft (tijden binnen het fragment), voor regels die in
// werkelijkheid 1,3 s later gezongen worden dan de tekst zegt
func fakeWords(lines []lyrLine, t0, shift float64, skipEvery int) []sttWord {
	var w []sttWord
	for i, ln := range lines {
		t := ln.T + shift - t0
		tk := tokens(ln.X)
		sp := 0.32 // woorden verdeeld over de regel, zoals bij echte zang
		if i+1 < len(lines) {
			sp = math.Max(0.18, math.Min(0.45, (lines[i+1].T-ln.T)/float64(len(tk)+1)))
		}
		for k, f := range tk {
			if skipEvery > 0 && (i+k)%skipEvery == 0 {
				continue // Whisper mist af en toe een woord
			}
			s := t + float64(k)*sp
			if s < 0 || s > 30 {
				continue
			}
			w = append(w, sttWord{W: f, S: s, E: s + 0.25})
		}
	}
	return w
}

func TestAlign(t *testing.T) {
	lines := []lyrLine{{30, "Tonight I'm gonna have myself a real good time"}, {36.5, "I feel alive"}, {38, "And the world I'll turn it inside out yeah"},
		{44, "I'm floating around in ecstasy"}, {48, "So don't stop me now don't stop me"}, {52, "Cause I'm having a good time"}, {57, "Don't stop me now"}}
	for _, shift := range []float64{1.3, -0.8, 0.2, 3.5} {
		w := fakeWords(lines, 28, shift, 5)
		r := alignLyrics(lines, w, 28)
		if !r.OK || math.Abs(float64(r.Offset)/1000-shift) > 0.25 {
			t.Fatalf("shift %.1f: %+v", shift, r)
		}
	}
	// Nederlands, met een verkeerd verstaan woord
	nl := []lyrLine{{20, "Het is een nacht die je normaal alleen in films ziet"}, {26, "Het is een nacht die wordt bezongen in het mooiste lied"}, {33, "Het is een nacht waarvan ik hoop dat die nooit meer overgaat"}}
	w := fakeWords(nl, 15, 0.9, 0)
	w[3].W = "normale"
	r := alignLyrics(nl, w, 15)
	if !r.OK || math.Abs(float64(r.Offset)/1000-0.9) > 0.25 {
		t.Fatalf("nl: %+v", r)
	}
	// rommel (Whisper hoort iets anders): geen uitslag
	junk := []sttWord{{W: "thanks", S: 1}, {W: "for", S: 1.3}, {W: "watching", S: 1.6}, {W: "music", S: 4}}
	if r := alignLyrics(lines, junk, 28); r.OK {
		t.Fatalf("rommel gaf toch een uitslag: %+v", r)
	}
}

func TestRing(t *testing.T) {
	x := make([]float32, 48000*3) // 3 s op 48 kHz
	for i := range x {
		x[i] = float32(math.Sin(float64(i) / 48000 * 2 * math.Pi * 200))
	}
	ringPush(x, 48000, time.Now())
	p, _ := ringSnapshot(2)
	if len(p) != 2*ringSR {
		t.Fatalf("len %d", len(p))
	}
	if len(pcmWav16(p)) != 44+len(p)*2 {
		t.Fatal("wav-lengte")
	}
}

// hele route: geluid in de ring, /lyrics/align, een nagebootste spraakherkenning
func TestAlignRoute(t *testing.T) {
	lines := []lyrLine{{36, "Baby close your eyes and listen to the music"}, {40, "And dig to the summer breeze"}, {44, "It's a groovy night and I can show you how to use it"},
		{48, "Come along with me and put your mind at ease"}, {52, "A little less conversation a little more action please"}, {57, "All this aggravation ain't satisfactioning me"}}
	const shift = 1.4
	var t0 float64
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/health") {
			w.Write([]byte(`{"ok":true,"whisper":true}`))
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"lang": "en", "words": fakeWords(lines, t0, shift, 4)})
	}))
	defer fake.Close()
	old := xttsURL
	xttsURL = fake.URL
	defer func() { xttsURL = old }()
	x := make([]float32, 48000*32)
	for i := range x {
		x[i] = float32(math.Sin(float64(i)*0.05)) * 0.3
	}
	now := time.Now()
	ringPush(x, 48000, now)
	pos := 62.0
	t0 = pos - 30
	mux := http.NewServeMux()
	registerLyricSync(mux)
	body, _ := json.Marshal(map[string]any{"lines": lines, "pos": pos, "at": now.UnixMilli()})
	req := httptest.NewRequest("POST", "/lyrics/align", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:5000"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var r alignResult
	json.Unmarshal(rec.Body.Bytes(), &r)
	if !r.OK || math.Abs(float64(r.Offset)/1000-shift) > 0.3 {
		t.Fatalf("route: %s", rec.Body.String())
	}
	t.Logf("route ok: %+v", r)
}

func TestPruneVoiceCache(t *testing.T) {
	oldRoot := root
	root = t.TempDir()
	defer func() { root = oldRoot }()
	d := filepath.Join(root, "piper", "cache")
	os.MkdirAll(d, 0755)
	big := make([]byte, 1<<20)
	for i := 0; i < 170; i++ {
		f := filepath.Join(d, fmt.Sprintf("%03d.wav", i))
		os.WriteFile(f, big, 0644)
		mt := time.Now().Add(-time.Duration(170-i) * time.Minute)
		if i < 5 {
			mt = time.Now().AddDate(0, 0, -40)
		}
		os.Chtimes(f, mt, mt)
	}
	os.WriteFile(filepath.Join(d, "cfg-x.json"), []byte("{}"), 0644)
	n, _ := pruneVoiceCache()
	left, _ := filepath.Glob(filepath.Join(d, "*.wav"))
	if len(left) != 100 || n != 70 {
		t.Fatalf("left %d removed %d", len(left), n)
	}
	if _, err := os.Stat(filepath.Join(d, "169.wav")); err != nil {
		t.Fatal("nieuwste is weg")
	}
	if _, err := os.Stat(filepath.Join(d, "cfg-x.json")); err != nil {
		t.Fatal("config weg")
	}
}
