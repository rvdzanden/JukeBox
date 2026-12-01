package main

// Meezingteksten via LRCLIB (https://lrclib.net, gratis, geen sleutel).
//
// De speler vraagt /lyrics?artist=..&title=..&dur=<seconden>. We nemen alleen een
// tekst met tijdcodes ("synced") waarvan de lengte binnen ~3 s overeenkomt met wat
// er echt speelt: een videoclip met een lang intro loopt anders scheef, en dan
// liever geen tekst dan een verkeerde. Resultaten (ook "niet gevonden") worden in
// de map "teksten-cache" bewaard, zodat het feest niet van internet afhangt voor
// nummers die al eens zijn opgezocht.

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type lrcItem struct {
	ID          int     `json:"id"`
	TrackName   string  `json:"trackName"`
	ArtistName  string  `json:"artistName"`
	Duration    float64 `json:"duration"`
	Instrumntl  bool    `json:"instrumental"`
	SyncedLyric string  `json:"syncedLyrics"`
}

type lyricsResp struct {
	Found    bool    `json:"found"`
	Synced   string  `json:"synced,omitempty"`
	Artist   string  `json:"artist,omitempty"`
	Title    string  `json:"title,omitempty"`
	Duration float64 `json:"duration,omitempty"`
	Reason   string  `json:"reason,omitempty"`
	At       string  `json:"at,omitempty"`
}

var lyricsMu sync.Mutex

func lyricsCacheFile(artist, title string, dur int) string {
	h := sha1.Sum([]byte(strings.ToLower(strings.TrimSpace(artist)) + "|" + strings.ToLower(strings.TrimSpace(title)) + "|" + strconv.Itoa(dur/4)))
	return filepath.Join(root, "teksten-cache", hex.EncodeToString(h[:8])+".json")
}

func handleLyrics(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	artist, title := strings.TrimSpace(q.Get("artist")), strings.TrimSpace(q.Get("title"))
	dur, _ := strconv.ParseFloat(q.Get("dur"), 64)
	if title == "" || dur < 20 {
		jsonOut(w, lyricsResp{Reason: "titel of lengte ontbreekt"})
		return
	}
	cf := lyricsCacheFile(artist, title, int(dur))
	if b, err := os.ReadFile(cf); err == nil {
		var c lyricsResp
		if json.Unmarshal(b, &c) == nil {
			// "niet gevonden" na een dag opnieuw proberen; gevonden teksten blijven
			if t, e := time.Parse(time.RFC3339, c.At); c.Found || (e == nil && time.Since(t) < 24*time.Hour) {
				if c.Found && math.Abs(c.Duration-dur) > 3.5 {
					c = lyricsResp{Reason: "lengte past niet"}
				}
				jsonOut(w, c)
				return
			}
		}
	}
	res, netErr := lrclibFind(artist, title, dur)
	if netErr == nil { // alleen echte antwoorden bewaren, geen netwerkfouten
		res.At = time.Now().Format(time.RFC3339)
		lyricsMu.Lock()
		os.MkdirAll(filepath.Dir(cf), 0755)
		b, _ := json.Marshal(res)
		os.WriteFile(cf, b, 0644)
		lyricsMu.Unlock()
	} else {
		res.Reason = "geen internet / LRCLIB onbereikbaar"
	}
	jsonOut(w, res)
}

func lrclibFind(artist, title string, dur float64) (lyricsResp, error) {
	best := func(items []lrcItem) *lrcItem {
		var pick *lrcItem
		for i := range items {
			it := &items[i]
			if it.Instrumntl || strings.TrimSpace(it.SyncedLyric) == "" {
				continue
			}
			d := math.Abs(it.Duration - dur)
			if d > 3.5 {
				continue
			}
			if pick == nil || d < math.Abs(pick.Duration-dur) {
				pick = it
			}
		}
		return pick
	}
	out := func(it *lrcItem) lyricsResp {
		return lyricsResp{Found: true, Synced: it.SyncedLyric, Artist: it.ArtistName, Title: it.TrackName, Duration: it.Duration}
	}
	// 1) exacte match (LRCLIB accepteert ±2 s verschil in lengte)
	if artist != "" {
		var it lrcItem
		u := "https://lrclib.net/api/get?artist_name=" + url.QueryEscape(artist) + "&track_name=" + url.QueryEscape(title) + "&duration=" + strconv.Itoa(int(math.Round(dur)))
		if err := webJSON(u, &it); err == nil {
			if p := best([]lrcItem{it}); p != nil {
				return out(p), nil
			}
		} else if !strings.Contains(err.Error(), "HTTP 404") {
			return lyricsResp{}, err
		}
	}
	// 2) zoeken en de versie met de best passende lengte nemen
	var items []lrcItem
	u := "https://lrclib.net/api/search?track_name=" + url.QueryEscape(title)
	if artist != "" {
		u += "&artist_name=" + url.QueryEscape(artist)
	}
	if err := webJSON(u, &items); err != nil {
		return lyricsResp{}, err
	}
	if p := best(items); p != nil {
		return out(p), nil
	}
	if len(items) > 0 {
		return lyricsResp{Reason: "wel tekst gevonden, maar geen versie met dezelfde lengte"}, nil
	}
	return lyricsResp{Reason: "geen tekst gevonden"}, nil
}
