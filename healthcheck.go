package main

// "Check vóór het feest": controleert alles wat tijdens een feest stuk kan gaan
// en geeft per onderdeel groen/oranje/rood terug. De speler voegt daar zijn eigen
// (browser-)controles aan toe, zoals de YouTube-speler, Hue en de playlist.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type checkItem struct {
	ID     string `json:"id"`
	Group  string `json:"group"`
	Label  string `json:"label"`
	Status string `json:"status"` // ok | warn | fail | off
	Detail string `json:"detail"`
}

func countFiles(dir string, exts ...string) int {
	n := 0
	filepath.Walk(filepath.Join(root, dir), func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi == nil || fi.IsDir() {
			return nil
		}
		l := strings.ToLower(fi.Name())
		for _, e := range exts {
			if strings.HasSuffix(l, e) {
				n++
				break
			}
		}
		return nil
	})
	return n
}

func urlReachable(u string, timeout time.Duration) (bool, time.Duration) {
	c := &http.Client{Timeout: timeout}
	t0 := time.Now()
	resp, err := c.Get(u)
	if err != nil {
		return false, 0
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	return resp.StatusCode < 500, time.Since(t0)
}

func handleHealthcheck(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mp3         []string `json:"mp3"`
		DjOn        bool     `json:"djOn"`
		Engine      string   `json:"engine"`
		PiperVoice  string   `json:"piperVoice"`
		XttsSpeaker string   `json:"xttsSpeaker"`
		Spotify     int      `json:"spotify"`
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	json.Unmarshal(body, &req)

	var mu sync.Mutex
	items := []checkItem{}
	add := func(c checkItem) { mu.Lock(); items = append(items, c); mu.Unlock() }
	var wg sync.WaitGroup

	// --- internet (parallel, met korte time-out) ---
	for _, t := range []struct{ id, label, url, why string }{
		{"net-yt", "YouTube", "https://www.youtube.com/iframe_api", "nodig voor videoclips en zoeken"},
		{"net-cdn", "Online bibliotheken", "https://cdnjs.cloudflare.com/ajax/libs/qrcodejs/1.0.0/qrcode.min.js", "QR-code en Milkdrop"},
	} {
		wg.Add(1)
		go func(id, label, u, why string) {
			defer wg.Done()
			if ok, d := urlReachable(u, 5*time.Second); ok {
				add(checkItem{id, "Internet", label, "ok", fmt.Sprintf("bereikbaar (%d ms)", d.Milliseconds())})
			} else {
				add(checkItem{id, "Internet", label, "fail", "niet bereikbaar — " + why})
			}
		}(t.id, t.label, t.url, t.why)
	}

	// --- DJ-stem ---
	wg.Add(1)
	go func() {
		defer wg.Done()
		bin, voices := piperBin(), piperVoiceList()
		st, det := "ok", fmt.Sprintf("%d stem(men)", len(voices))
		if bin == "" {
			st, det = "fail", "piper.exe niet gevonden in de map piper"
		} else if len(voices) == 0 {
			st, det = "fail", "geen stemmodellen (.onnx) in de map piper"
		} else {
			// echte proefopname, zodat ook een kapot stemmodel boven water komt
			v, _ := findVoice(req.PiperVoice)
			t0 := time.Now()
			piperMu.Lock()
			_, err := synthOne("Test.", v, sayOpts{Rate: 1, Pause: 0.2})
			piperMu.Unlock()
			if err != nil {
				st, det = "fail", "proefopname met "+v.Name+" mislukt: "+err.Error()
			} else {
				det += fmt.Sprintf(", proefopname %s ok (%d ms)", strings.TrimSuffix(v.Name, ".onnx"), time.Since(t0).Milliseconds())
			}
		}
		if !req.DjOn && st == "fail" {
			st = "warn"
		}
		add(checkItem{"piper", "Virtuele DJ", "Piper", st, det})

		if req.Engine == "xtts" || xttsInstalled() {
			xs, xd := "off", "niet geïnstalleerd (optioneel)"
			if xttsInstalled() {
				if h, err := xttsGetHealth(1500 * time.Millisecond); err == nil {
					switch {
					case h.OK:
						if d, err := xttsProbe(req.XttsSpeaker); err != nil {
							xs, xd = "fail", "server draait, maar spreken mislukt: "+err.Error()
						} else {
							xs, xd = "ok", fmt.Sprintf("draait op %s, proefzin in %d ms (%d ingebouwde + %d eigen stemmen)", h.Device, d.Milliseconds(), len(h.Speakers), len(h.Custom))
							if h.Device == "cpu" {
								xs, xd = "warn", "draait op de CPU (geen CUDA) — traag"
							}
						}
					case h.Loading:
						xs, xd = "warn", "model wordt nog geladen…"
					default:
						xs, xd = "fail", "fout: "+h.Error
					}
				} else if req.Engine == "xtts" {
					go ensureXtts()
					xs, xd = "warn", "server draait nog niet — wordt nu gestart (DJ gebruikt zolang Piper)"
					if le := xttsLogError(); le != "" {
						xs, xd = "fail", "server start niet: "+le
					}
				} else {
					xs, xd = "off", "geïnstalleerd, niet in gebruik"
				}
			} else if req.Engine == "xtts" {
				xs, xd = "fail", "gekozen als engine maar niet geïnstalleerd — start xtts\\installeer-xtts.bat"
			}
			add(checkItem{"xtts", "Virtuele DJ", "XTTS-v2 (GPU)", xs, xd})
		}
	}()

	// --- bestanden en mappen ---
	missing := []string{}
	for _, p := range req.Mp3 {
		clean := filepath.Clean(filepath.FromSlash(strings.TrimPrefix(p, "/")))
		if strings.HasPrefix(clean, "..") || !fileExists(filepath.Join(root, clean)) {
			missing = append(missing, filepath.Base(clean))
		}
	}
	switch {
	case len(req.Mp3) == 0:
		add(checkItem{"mp3", "Playlist", "Eigen mp3's", "off", "geen mp3's in de playlist"})
	case len(missing) == 0:
		add(checkItem{"mp3", "Playlist", "Eigen mp3's", "ok", fmt.Sprintf("alle %d bestanden aanwezig", len(req.Mp3))})
	default:
		ex := strings.Join(missing[:min(3, len(missing))], ", ")
		add(checkItem{"mp3", "Playlist", "Eigen mp3's", "fail", fmt.Sprintf("%d van %d ontbreken (bv. %s)", len(missing), len(req.Mp3), ex)})
	}
	if req.Spotify > 0 {
		add(checkItem{"spotify", "Playlist", "Spotify-nummers", "warn",
			fmt.Sprintf("%d nummer(s): log in de browser in met Spotify Premium, anders speelt alleen 30 s", req.Spotify)})
	}
	if id, _ := readSpotifyKey(); id == "" {
		add(checkItem{"spkey", "Playlist", "Spotify-zoeken", "off", "geen API-sleutel in spotify-api.txt (zoeken op YouTube werkt wel)"})
	} else {
		add(checkItem{"spkey", "Playlist", "Spotify-zoeken", "ok", "API-sleutel aanwezig"})
	}

	tp := filepath.Join(root, ".schrijftest")
	if err := os.WriteFile(tp, []byte("ok"), 0644); err != nil {
		add(checkItem{"write", "Systeem", "Schrijven in de jukebox-map", "fail", "kan niet schrijven: playlist en instellingen worden niet bewaard"})
	} else {
		os.Remove(tp)
		add(checkItem{"write", "Systeem", "Schrijven in de jukebox-map", "ok", "playlist, instellingen en selfies worden bewaard"})
	}
	if fileExists(filepath.Join(root, "settings.json")) {
		add(checkItem{"settings", "Systeem", "Instellingen (settings.json)", "ok", "opgeslagen naast de exe"})
	} else {
		add(checkItem{"settings", "Systeem", "Instellingen (settings.json)", "warn", "nog niet opgeslagen"})
	}
	if adminPass() == "" {
		add(checkItem{"admin", "Systeem", "Beheer-wachtwoord", "warn", "geen wachtwoord in admin.txt: iedereen op de wifi kan de bediening openen"})
	} else {
		add(checkItem{"admin", "Systeem", "Beheer-wachtwoord", "ok", "ingesteld"})
	}
	add(checkItem{"media", "Systeem", "Mappen", "ok", fmt.Sprintf("%d gifs, %d foto's, %d video's, %d visual-plugins",
		countFiles("gifs", ".gif", ".webp", ".png"), countFiles("fotos", ".jpg", ".jpeg", ".png", ".webp"),
		countFiles("videos", ".mp4", ".webm"), countFiles("visuals", ".js"))})

	wg.Wait()
	jsonOut(w, items)
}

func readSpotifyKey() (string, string) {
	b, err := os.ReadFile(filepath.Join(root, "spotify-api.txt"))
	if err != nil {
		return "", ""
	}
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if p := strings.SplitN(l, ":", 2); len(p) == 2 && len(p[0]) > 10 && len(p[1]) > 10 {
			return strings.TrimSpace(p[0]), strings.TrimSpace(p[1])
		}
	}
	return "", ""
}
