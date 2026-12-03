package main

// Logboek en "feest loopt nog" voor de speler.
//
// - /partystate: de laatst bekende afspeelpositie (uit de 'pos'-berichten van de speler).
//   Laadt de speler-pagina opnieuw terwijl het feest bezig is, dan gaat hij daar verder.
// - /log: korte regels van de speler (pauze, play, overslaan, wie deed het) in logboek.txt,
//   zodat je achteraf kunt zien waarom de muziek stilviel.

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	partyMu      sync.Mutex
	partyLastPos string
	partyLastAt  time.Time
	logMu        sync.Mutex
)

func registerLogboek(mux *http.ServeMux) {
	mux.HandleFunc("/partystate", func(w http.ResponseWriter, r *http.Request) {
		partyMu.Lock()
		pos, at := partyLastPos, partyLastAt
		partyMu.Unlock()
		out := map[string]any{"age": -1}
		if pos != "" {
			var m map[string]any
			if json.Unmarshal([]byte(pos), &m) == nil {
				out["pos"] = m
				out["age"] = time.Since(at).Milliseconds()
			}
		}
		jsonOut(w, out)
	})
	mux.HandleFunc("/log", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			b, _ := os.ReadFile(filepath.Join(root, "logboek.txt"))
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Write(b)
			return
		}
		if !isAdmin(r) {
			http.Error(w, "forbidden", 403)
			return
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
		line := strings.ReplaceAll(strings.TrimSpace(string(b)), "\n", " ")
		if line == "" {
			return
		}
		logMu.Lock()
		defer logMu.Unlock()
		p := filepath.Join(root, "logboek.txt")
		old, _ := os.ReadFile(p)
		lines := strings.Split(strings.TrimRight(string(old), "\n"), "\n")
		if len(lines) > 1500 { // alleen de laatste ~1500 regels bewaren
			lines = lines[len(lines)-1200:]
		}
		if len(lines) == 1 && lines[0] == "" {
			lines = nil
		}
		lines = append(lines, time.Now().Format("2006-01-02 15:04:05")+"  "+line)
		os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0644)
	})
}
