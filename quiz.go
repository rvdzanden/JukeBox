package main

// Muziekquiz: de speler (master) start een meerkeuzevraag, gasten antwoorden op
// hun telefoon via de gewone gastenpagina, de server houdt tijd en punten bij en
// maakt na afloop de uitslag bekend. Het goede antwoord gaat pas bij de uitslag
// naar de telefoons. De stand wordt bewaard in quiz.json.

import (
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type quizAnswer struct {
	Optie int    `json:"optie"`
	T     int64  `json:"t"`
	Naam  string `json:"naam"`
}

type quizScore struct {
	Naam     string `json:"naam"`
	Punten   int    `json:"punten"`
	Goed     int    `json:"goed"`
	Gespeeld int    `json:"gespeeld"`
}

type quizQuestion struct {
	QID     string   `json:"qid"`
	Vraag   string   `json:"vraag"`
	Opties  []string `json:"opties"`
	Soort   string   `json:"soort"`
	TrackID string   `json:"trackId,omitempty"`
	Start   int64    `json:"start"`
	Eind    int64    `json:"eind"`
	goed    int
	answers map[string]*quizAnswer
	timer   *time.Timer
}

type quizResult struct {
	QID       string           `json:"qid"`
	Goed      int              `json:"goed"`
	Verdeling []int            `json:"verdeling"`
	Aantal    int              `json:"aantal"`
	Snelste   string           `json:"snelste,omitempty"`
	AantalOK  int              `json:"aantalGoed"`
	Top       []map[string]any `json:"top"`
	Vraag     string           `json:"vraag"`
	Opties    []string         `json:"opties"`
	Soort     string           `json:"soort"`
	TrackID   string           `json:"trackId,omitempty"`
	punten    map[string]int
	antwoord  map[string]int
}

var (
	quizMu     sync.Mutex
	quizCur    *quizQuestion
	quizLast   *quizResult
	quizScores map[string]*quizScore
)

func quizPath() string { return filepath.Join(root, "quiz.json") }

func quizLoad() {
	if quizScores != nil {
		return
	}
	quizScores = map[string]*quizScore{}
	if b, err := os.ReadFile(quizPath()); err == nil {
		json.Unmarshal(b, &quizScores)
	}
}

func quizSaveLocked() {
	b, _ := json.MarshalIndent(quizScores, "", " ")
	tmp := quizPath() + ".tmp"
	if os.WriteFile(tmp, b, 0644) == nil {
		os.Rename(tmp, quizPath())
	}
}

func quizGuestName(cid, naam string) string {
	naam = strings.TrimSpace(naam)
	if r := []rune(naam); len(r) > 24 {
		naam = string(r[:24])
	}
	if naam != "" {
		return naam
	}
	h := sha1.Sum([]byte(cid))
	return "Gast " + fmt.Sprint(int(h[0])%90+10)
}

func quizPublic(q *quizQuestion) map[string]any {
	now := time.Now().UnixMilli()
	rest := q.Eind - now
	if rest < 0 {
		rest = 0
	}
	return map[string]any{"type": "quiz", "action": "start", "qid": q.QID, "vraag": q.Vraag, "opties": q.Opties,
		"soort": q.Soort, "trackId": q.TrackID, "eind": q.Eind, "rest": rest, "duur": q.Eind - q.Start, "aantal": len(q.answers)}
}

func quizTopLocked(n int) []map[string]any {
	type kv struct {
		cid string
		s   *quizScore
	}
	all := []kv{}
	for c, s := range quizScores {
		if s.Gespeeld > 0 {
			all = append(all, kv{c, s})
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].s.Punten != all[j].s.Punten {
			return all[i].s.Punten > all[j].s.Punten
		}
		return all[i].s.Goed > all[j].s.Goed
	})
	out := []map[string]any{}
	for i, x := range all {
		if i >= n {
			break
		}
		out = append(out, map[string]any{"naam": x.s.Naam, "punten": x.s.Punten, "goed": x.s.Goed})
	}
	return out
}

// quizReveal: tijd om; punten tellen en de uitslag rondsturen.
func quizReveal(qid string) {
	quizMu.Lock()
	q := quizCur
	if q == nil || q.QID != qid {
		quizMu.Unlock()
		return
	}
	quizCur = nil
	quizLoad()
	dur := float64(q.Eind - q.Start)
	res := &quizResult{QID: q.QID, Goed: q.goed, Verdeling: make([]int, len(q.Opties)), Aantal: len(q.answers),
		Vraag: q.Vraag, Opties: q.Opties, Soort: q.Soort, TrackID: q.TrackID, punten: map[string]int{}, antwoord: map[string]int{}}
	var fastest int64 = 1 << 62
	for cid, a := range q.answers {
		if a.Optie >= 0 && a.Optie < len(res.Verdeling) {
			res.Verdeling[a.Optie]++
		}
		res.antwoord[cid] = a.Optie
		s := quizScores[cid]
		if s == nil {
			s = &quizScore{}
			quizScores[cid] = s
		}
		s.Naam = a.Naam
		s.Gespeeld++
		if a.Optie == q.goed {
			// 100 punten voor goed, tot 50 extra voor snelheid
			frac := 1 - float64(a.T-q.Start)/dur
			if frac < 0 {
				frac = 0
			}
			p := 100 + int(50*frac+0.5)
			s.Punten += p
			s.Goed++
			res.punten[cid] = p
			res.AantalOK++
			if a.T < fastest {
				fastest, res.Snelste = a.T, a.Naam
			}
		}
	}
	res.Top = quizTopLocked(5)
	quizLast = res
	quizSaveLocked()
	msg := map[string]any{"type": "quiz", "action": "reveal", "qid": res.QID, "goed": res.Goed, "verdeling": res.Verdeling,
		"aantal": res.Aantal, "aantalGoed": res.AantalOK, "snelste": res.Snelste, "top": res.Top,
		"vraag": res.Vraag, "opties": res.Opties, "soort": res.Soort, "trackId": res.TrackID}
	quizMu.Unlock()
	aiBroadcast(mustJSON(msg))
}

func registerQuiz(mux *http.ServeMux) {
	// speler: vraag starten
	mux.HandleFunc("/quiz/start", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !isAdmin(r) {
			http.Error(w, "forbidden", 403)
			return
		}
		var in struct {
			Vraag   string   `json:"vraag"`
			Opties  []string `json:"opties"`
			Goed    int      `json:"goed"`
			Soort   string   `json:"soort"`
			TrackID string   `json:"trackId"`
			Duur    int      `json:"duur"`
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<15))
		if json.Unmarshal(b, &in) != nil || strings.TrimSpace(in.Vraag) == "" || len(in.Opties) < 2 || len(in.Opties) > 4 || in.Goed < 0 || in.Goed >= len(in.Opties) {
			http.Error(w, "ongeldige vraag", 400)
			return
		}
		if in.Duur < 10 || in.Duur > 90 {
			in.Duur = 30
		}
		quizMu.Lock()
		if quizCur != nil && quizCur.timer != nil {
			quizCur.timer.Stop()
		}
		now := time.Now().UnixMilli()
		q := &quizQuestion{QID: fmt.Sprintf("q%d", now), Vraag: in.Vraag, Opties: in.Opties, Soort: in.Soort, TrackID: in.TrackID,
			Start: now, Eind: now + int64(in.Duur)*1000, goed: in.Goed, answers: map[string]*quizAnswer{}}
		quizCur = q
		qid := q.QID
		q.timer = time.AfterFunc(time.Duration(in.Duur)*time.Second, func() { quizReveal(qid) })
		msg := quizPublic(q)
		quizMu.Unlock()
		aiBroadcast(mustJSON(msg))
		jsonOut(w, map[string]any{"ok": true, "qid": qid})
	})

	// speler: vraag afbreken (zonder punten)
	mux.HandleFunc("/quiz/stop", func(w http.ResponseWriter, r *http.Request) {
		if !isAdmin(r) {
			http.Error(w, "forbidden", 403)
			return
		}
		quizMu.Lock()
		if quizCur != nil && quizCur.timer != nil {
			quizCur.timer.Stop()
		}
		quizCur = nil
		quizMu.Unlock()
		aiBroadcast(mustJSON(map[string]any{"type": "quiz", "action": "stop"}))
		jsonOut(w, map[string]any{"ok": true})
	})

	// speler: stand wissen
	mux.HandleFunc("/quiz/reset", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !isAdmin(r) {
			http.Error(w, "forbidden", 403)
			return
		}
		quizMu.Lock()
		quizScores = map[string]*quizScore{}
		quizLast = nil
		quizSaveLocked()
		quizMu.Unlock()
		aiBroadcast(mustJSON(map[string]any{"type": "quiz", "action": "reset"}))
		jsonOut(w, map[string]any{"ok": true})
	})

	// gast: antwoord geven
	mux.HandleFunc("/quiz/answer", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST", 405)
			return
		}
		var in struct {
			QID   string `json:"qid"`
			Cid   string `json:"cid"`
			Naam  string `json:"naam"`
			Optie int    `json:"optie"`
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<12))
		if json.Unmarshal(b, &in) != nil || in.Cid == "" || len(in.Cid) > 80 {
			http.Error(w, "ongeldig", 400)
			return
		}
		if isBlockedKey(in.Cid, clientIP(r)) {
			jsonOut(w, map[string]any{"ok": false, "reden": "geblokkeerd"})
			return
		}
		now := time.Now().UnixMilli()
		quizMu.Lock()
		q := quizCur
		if q == nil || q.QID != in.QID || now > q.Eind+600 {
			quizMu.Unlock()
			jsonOut(w, map[string]any{"ok": false, "reden": "te laat"})
			return
		}
		if in.Optie < 0 || in.Optie >= len(q.Opties) {
			quizMu.Unlock()
			http.Error(w, "ongeldig", 400)
			return
		}
		if _, dup := q.answers[in.Cid]; dup {
			quizMu.Unlock()
			jsonOut(w, map[string]any{"ok": false, "reden": "al geantwoord"})
			return
		}
		q.answers[in.Cid] = &quizAnswer{Optie: in.Optie, T: now, Naam: quizGuestName(in.Cid, in.Naam)}
		n := len(q.answers)
		quizMu.Unlock()
		aiBroadcast(mustJSON(map[string]any{"type": "quiz", "action": "count", "qid": in.QID, "aantal": n}))
		jsonOut(w, map[string]any{"ok": true})
	})

	// iedereen: huidige toestand (voor wie de pagina net opent)
	mux.HandleFunc("/quiz/state", func(w http.ResponseWriter, r *http.Request) {
		quizMu.Lock()
		defer quizMu.Unlock()
		out := map[string]any{}
		if quizCur != nil {
			out["actief"] = quizPublic(quizCur)
		}
		jsonOut(w, out)
	})

	// gast: eigen uitslag en stand
	mux.HandleFunc("/quiz/me", func(w http.ResponseWriter, r *http.Request) {
		cid := r.URL.Query().Get("cid")
		quizMu.Lock()
		defer quizMu.Unlock()
		quizLoad()
		out := map[string]any{"punten": 0, "rang": 0, "spelers": 0}
		if s := quizScores[cid]; s != nil {
			out["punten"], out["goedTotaal"], out["gespeeld"] = s.Punten, s.Goed, s.Gespeeld
		}
		// rang
		type kv struct{ p, g int }
		all := []kv{}
		for _, s := range quizScores {
			if s.Gespeeld > 0 {
				all = append(all, kv{s.Punten, s.Goed})
			}
		}
		out["spelers"] = len(all)
		if s := quizScores[cid]; s != nil && s.Gespeeld > 0 {
			rang := 1
			for _, x := range all {
				if x.p > s.Punten || (x.p == s.Punten && x.g > s.Goed) {
					rang++
				}
			}
			out["rang"] = rang
		}
		if quizLast != nil {
			l := map[string]any{"qid": quizLast.QID, "goed": quizLast.Goed}
			if a, ok := quizLast.antwoord[cid]; ok {
				l["jouwAntwoord"] = a
				l["punten"] = quizLast.punten[cid]
			}
			out["laatste"] = l
		}
		jsonOut(w, out)
	})

	// speler: stand voor op het scherm
	mux.HandleFunc("/quiz/top", func(w http.ResponseWriter, r *http.Request) {
		quizMu.Lock()
		defer quizMu.Unlock()
		quizLoad()
		jsonOut(w, map[string]any{"top": quizTopLocked(10)})
	})
}

// voor de Feestcheck/README: hoeveel spelers hebben meegedaan
func quizPlayers() int {
	quizMu.Lock()
	defer quizMu.Unlock()
	quizLoad()
	n := 0
	for _, s := range quizScores {
		if s.Gespeeld > 0 {
			n++
		}
	}
	return n
}
