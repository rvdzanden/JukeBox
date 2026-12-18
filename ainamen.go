package main

// Namen en weetjes voor de DJ.
//
// Claude zoekt nummers op (MusicBrainz + Wikipedia, via de jukebox zelf), legt de
// juiste artiest/titel vast (plus hoe je ze uitspreekt) en mag een kort weetje
// opslaan — maar alleen over een nummer dat hij in dezelfde ronde echt heeft
// opgezocht, en elk getal in het weetje moet in de bron voorkomen. Alles komt in
// namen.json naast de exe, zodat elk nummer maar één keer opgezocht hoeft te worden.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type aiWeetje struct {
	Tekst string `json:"tekst"`
	Bron  string `json:"bron"`
}

type aiQuiz struct {
	Vraag  string   `json:"vraag"`
	Opties []string `json:"opties"`
	Goed   int      `json:"goed"`
	Bron   string   `json:"bron"`
}

type aiNaam struct {
	Artiest       string     `json:"artiest"`
	Titel         string     `json:"titel"`
	SpreekArtiest string     `json:"spreek_artiest,omitempty"`
	SpreekTitel   string     `json:"spreek_titel,omitempty"`
	Jaar          string     `json:"jaar,omitempty"`
	Weetjes       []aiWeetje `json:"weetjes,omitempty"`
	Quiz          []aiQuiz   `json:"quiz,omitempty"`
	TekstOffset   int        `json:"tekstOffset,omitempty"` // correctie meezingtekst (ms, + = later)
	TekstAuto     bool       `json:"tekstAuto,omitempty"`   // automatisch gemeten (Whisper)
	Gecontroleerd string     `json:"gecontroleerd"`
}

var (
	namenMu sync.Mutex
	namen   map[string]*aiNaam
	// per ronde: track-id -> tekst van de opgezochte bron (voor de getallencontrole)
	aiLooked = map[string]string{}
)

func namenPath() string { return filepath.Join(root, "namen.json") }

func loadNamen() {
	namenMu.Lock()
	defer namenMu.Unlock()
	if namen != nil {
		return
	}
	namen = map[string]*aiNaam{}
	if b, err := os.ReadFile(namenPath()); err == nil {
		json.Unmarshal(b, &namen)
	}
}

func saveNamenLocked() {
	b, _ := json.MarshalIndent(namen, "", "  ")
	tmp := namenPath() + ".tmp"
	if os.WriteFile(tmp, b, 0644) == nil {
		os.Rename(tmp, namenPath())
	}
}

// GET /aidj/names -> alle vastgelegde namen en weetjes (voor de speler)
func handleAiNames(w http.ResponseWriter, r *http.Request) {
	loadNamen()
	if r.Method == http.MethodPost { // {"wis":"<sleutel>"} of {"wisAlles":true}
		if !isAdmin(r) {
			http.Error(w, "forbidden", 403)
			return
		}
		var req struct {
			Wis         string `json:"wis"`
			WisAlles    bool   `json:"wisAlles"`
			Key         string `json:"key"`
			TekstOffset *int   `json:"tekstOffset"`
			TekstAuto   *bool  `json:"tekstAuto"`
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<14))
		json.Unmarshal(b, &req)
		namenMu.Lock()
		if req.Key != "" && req.TekstOffset != nil { // correctie van de meezingtekst voor één nummer
			o := *req.TekstOffset
			if o > 15000 {
				o = 15000
			} else if o < -15000 {
				o = -15000
			}
			e := namen[req.Key]
			if e == nil {
				e = &aiNaam{}
				namen[req.Key] = e
			}
			e.TekstOffset = o
			if req.TekstAuto != nil {
				e.TekstAuto = *req.TekstAuto
			}
			saveNamenLocked()
			cp := *e
			namenMu.Unlock()
			aiBroadcast(mustJSON(map[string]interface{}{"type": "aidj", "action": "names", "key": req.Key, "naam": cp}))
			jsonOut(w, map[string]any{"ok": true, "tekstOffset": o})
			return
		}
		if req.WisAlles {
			namen = map[string]*aiNaam{}
		} else if req.Wis != "" {
			delete(namen, req.Wis)
		}
		saveNamenLocked()
		namenMu.Unlock()
		aiBroadcast(mustJSON(map[string]interface{}{"type": "aidj", "action": "namesreload"}))
	}
	namenMu.Lock()
	b, _ := json.Marshal(namen)
	namenMu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}

// ---------- opzoeken ----------

var webClient = &http.Client{Timeout: 12 * time.Second}

const webUA = "LolaJukebox/3 (https://github.com/rvdzanden/JukeBox)"

func webJSON(u string, v interface{}) error {
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", webUA)
	req.Header.Set("Accept", "application/json")
	resp, err := webClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(v)
}

var mbMu sync.Mutex
var mbLast time.Time

type mbHit struct {
	Artiest string   `json:"artiest"`
	Titel   string   `json:"titel"`
	Jaar    string   `json:"eerste_uitgave,omitempty"`
	Albums  []string `json:"op,omitempty"`
	Score   int      `json:"score"`
}

func mbEsc(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

// musicBrainz zoekt opnames (max 1 verzoek per seconde, zoals MusicBrainz vraagt).
func musicBrainz(artiest, titel string) ([]mbHit, error) {
	mbMu.Lock()
	if d := time.Since(mbLast); d < 1100*time.Millisecond {
		time.Sleep(1100*time.Millisecond - d)
	}
	mbLast = time.Now()
	mbMu.Unlock()
	q := `recording:"` + mbEsc(titel) + `"`
	if artiest != "" {
		q += ` AND artist:"` + mbEsc(artiest) + `"`
	}
	var j struct {
		Recordings []struct {
			Title        string `json:"title"`
			Score        int    `json:"score"`
			FirstRelease string `json:"first-release-date"`
			ArtistCredit []struct {
				Name       string `json:"name"`
				JoinPhrase string `json:"joinphrase"`
			} `json:"artist-credit"`
			Releases []struct {
				Title string `json:"title"`
			} `json:"releases"`
		} `json:"recordings"`
	}
	if err := webJSON("https://musicbrainz.org/ws/2/recording?fmt=json&limit=8&query="+url.QueryEscape(q), &j); err != nil {
		return nil, err
	}
	out := []mbHit{}
	seen := map[string]bool{}
	for _, r := range j.Recordings {
		a := ""
		for _, c := range r.ArtistCredit {
			a += c.Name + c.JoinPhrase
		}
		k := strings.ToLower(a + "|" + r.Title)
		if seen[k] {
			continue
		}
		seen[k] = true
		h := mbHit{Artiest: a, Titel: r.Title, Score: r.Score}
		if len(r.FirstRelease) >= 4 {
			h.Jaar = r.FirstRelease
		}
		for i, rel := range r.Releases {
			if i >= 3 {
				break
			}
			h.Albums = append(h.Albums, rel.Title)
		}
		out = append(out, h)
		if len(out) >= 4 {
			break
		}
	}
	return out, nil
}

type wikiHit struct {
	Taal  string `json:"taal"`
	Titel string `json:"artikel"`
	URL   string `json:"url"`
	Tekst string `json:"tekst"`
}

var (
	reRef     = regexp.MustCompile(`(?s)<ref[^>/]*/>|<ref[^>]*>.*?</ref>`)
	reComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	reFile    = regexp.MustCompile(`\[\[(Bestand|File|Afbeelding|Image):[^\]]*\]\]`)
	reHead    = regexp.MustCompile(`(?m)^(=+)\s*(.*?)\s*=+\s*$`)
)

// wikipedia zoekt het artikel over het nummer (eerst NL, dan EN) en geeft de
// inleiding (met infobox) en het stuk over hitnoteringen terug, als wikitekst.
var (
	wikiMu     sync.Mutex
	wikiLast   time.Time
	wikiCache  = map[string]*wikiHit{}
	reNonAlnum = regexp.MustCompile(`[^\pL\pN]+`)
	reDisamb   = regexp.MustCompile(`(?i)\{\{\s*(dp|dpintro|doorverwijspagina|disambiguation|disambig|hndis|song ?disambiguation)\b`)
)

func normWord(s string) string { return reNonAlnum.ReplaceAllString(strings.ToLower(s), "") }

// wikiJSON: Wikipedia beleefd bevragen (max ±1 verzoek per seconde)
func wikiJSON(u string, v interface{}) error {
	wikiMu.Lock()
	if d := time.Since(wikiLast); d < 900*time.Millisecond {
		time.Sleep(900*time.Millisecond - d)
	}
	wikiLast = time.Now()
	wikiMu.Unlock()
	return webJSON(u, v)
}

func wikipedia(artiest, titel string) *wikiHit {
	ck := strings.ToLower(artiest + "|" + titel)
	wikiMu.Lock()
	if h, ok := wikiCache[ck]; ok {
		wikiMu.Unlock()
		return h
	}
	wikiMu.Unlock()
	h := wikipediaFetch(artiest, titel)
	if h != nil { // mislukt (bv. even te druk)? later opnieuw proberen
		wikiMu.Lock()
		wikiCache[ck] = h
		wikiMu.Unlock()
	}
	return h
}

func wikipediaFetch(artiest, titel string) *wikiHit {
	na := normWord(artiest)
	for _, lang := range []string{"nl", "en"} {
		api := "https://" + lang + ".wikipedia.org/w/api.php"
		var s struct {
			Query struct {
				Search []struct {
					Title string `json:"title"`
				} `json:"search"`
			} `json:"query"`
		}
		term := titel + " " + artiest
		if wikiJSON(api+"?action=query&list=search&format=json&srlimit=6&srsearch="+url.QueryEscape(term), &s) != nil {
			continue
		}
		// kandidaten: titel van het artikel bevat de songtitel; met de artiest erin eerst
		nt := normWord(titel)
		cands := []string{}
		for pass := 0; pass < 2; pass++ {
			for _, h := range s.Query.Search {
				nh := normWord(h.Title)
				if nt == "" || !strings.Contains(nh, nt) {
					continue
				}
				withArtist := na != "" && strings.Contains(nh, na)
				if (pass == 0) == withArtist {
					cands = append(cands, h.Title)
				}
			}
		}
		page, wtRaw := "", ""
		for i, c := range cands {
			if i >= 3 {
				break
			}
			var p struct {
				Parse struct {
					Wikitext string `json:"wikitext"`
				} `json:"parse"`
			}
			if wikiJSON(api+"?action=parse&prop=wikitext&format=json&formatversion=2&redirects=1&page="+url.QueryEscape(c), &p) != nil {
				continue
			}
			w := p.Parse.Wikitext
			if reDisamb.MatchString(w) { // doorverwijspagina
				continue
			}
			if na != "" && !strings.Contains(normWord(w), na) { // gaat niet over deze artiest
				continue
			}
			page, wtRaw = c, w
			break
		}
		if page == "" {
			continue
		}
		wt := reComment.ReplaceAllString(wtRaw, "")
		wt = reRef.ReplaceAllString(wt, "")
		wt = reFile.ReplaceAllString(wt, "")
		// inleiding = alles voor de eerste kop; plus kopjes over hitlijsten
		intro, rest := wt, ""
		if loc := reHead.FindStringIndex(wt); loc != nil {
			intro, rest = wt[:loc[0]], wt[loc[0]:]
		}
		if len(intro) > 3500 {
			intro = intro[:3500] + " …"
		}
		charts := ""
		heads := reHead.FindAllStringSubmatchIndex(rest, -1)
		for i, h := range heads {
			name := strings.ToLower(rest[h[4]:h[5]])
			if strings.Contains(name, "hitnotering") || strings.Contains(name, "hitlijst") || strings.Contains(name, "chart") || strings.Contains(name, "top 40") || strings.Contains(name, "top 2000") {
				end := len(rest)
				for _, h2 := range heads[i+1:] {
					if h2[3]-h2[2] <= h[3]-h[2] { // volgende kop van hetzelfde of hoger niveau
						end = h2[0]
						break
					}
				}
				part := rest[h[0]:end]
				if len(part) > 4000 {
					part = part[:4000] + " …"
				}
				charts += part + "\n"
				if len(charts) > 6000 {
					break
				}
			}
		}
		return &wikiHit{Taal: lang, Titel: page,
			URL:   "https://" + lang + ".wikipedia.org/wiki/" + url.PathEscape(strings.ReplaceAll(page, " ", "_")),
			Tekst: strings.TrimSpace(intro + "\n" + charts)}
	}
	return nil
}

// ---------- hulpjes voor de tools ----------

// trackKey: dezelfde sleutel als de speler gebruikt (videoId of mp3-pad).
func trackKey(t *aiTrack) string {
	if t.VideoID != "" {
		return t.VideoID
	}
	return t.Src
}

// findAnyTrack zoekt een id in nu, wachtrij en de lijst met ongecontroleerde namen.
func findAnyTrack(id string) *aiTrack {
	if aiSt == nil {
		return nil
	}
	if aiSt.Huidig != nil && aiSt.Huidig.ID == id {
		return aiSt.Huidig
	}
	for i := range aiSt.Wachtrij {
		if aiSt.Wachtrij[i].ID == id {
			return &aiSt.Wachtrij[i]
		}
	}
	for i := range aiSt.Ongecontroleerd {
		if aiSt.Ongecontroleerd[i].ID == id {
			return &aiSt.Ongecontroleerd[i]
		}
	}
	return nil
}

var reDigits = regexp.MustCompile(`\d+`)

// factNumbersOK: elk getal in het weetje moet ook in de opgezochte bron staan.
func factNumbersOK(fact, source string) (bool, string) {
	src := " " + source + " "
	for _, n := range reDigits.FindAllString(fact, -1) {
		if !regexp.MustCompile(`(^|\D)` + n + `(\D|$)`).MatchString(src) {
			return false, n
		}
	}
	return true, ""
}

func aiCallNameTool(name string, a map[string]interface{}) (string, bool) {
	loadNamen()
	id := argStr(a, "id")
	aiMu.Lock()
	tr := findAnyTrack(id)
	var t aiTrack
	if tr != nil {
		t = *tr
	}
	aiMu.Unlock()
	if tr == nil {
		return "Onbekend id; gebruik een id uit bekijk_feest (nu, wachtrij of ongecontroleerd).", true
	}
	key := trackKey(&t)
	if key == "" {
		return "Dit nummer heeft geen vaste sleutel (Spotify?); sla het over.", true
	}

	switch name {
	case "zoek_info":
		artiest, titel := argStr(a, "artiest"), argStr(a, "titel")
		if titel == "" {
			titel = t.Titel
		}
		if artiest == "" {
			artiest = t.Artiest
		}
		res := map[string]interface{}{"gezocht": map[string]string{"artiest": artiest, "titel": titel}}
		var srcText strings.Builder
		if hits, err := musicBrainz(artiest, titel); err == nil {
			res["musicbrainz"] = hits
			b, _ := json.Marshal(hits)
			srcText.Write(b)
		} else {
			res["musicbrainz_fout"] = err.Error()
		}
		if w := wikipedia(artiest, titel); w != nil {
			res["wikipedia"] = w
			srcText.WriteString("\n" + w.Tekst)
		} else {
			res["wikipedia"] = "geen artikel gevonden"
		}
		aiMu.Lock()
		aiLooked[id] = srcText.String()
		aiMu.Unlock()
		b, _ := json.MarshalIndent(res, "", " ")
		return string(b), false

	case "zet_namen":
		artiest, titel := argStr(a, "artiest"), argStr(a, "titel")
		if artiest == "" || titel == "" {
			return "Geef artiest én titel.", true
		}
		cut := func(s string, n int) string {
			if r := []rune(s); len(r) > n {
				return string(r[:n])
			}
			return s
		}
		namenMu.Lock()
		e := namen[key]
		if e == nil {
			e = &aiNaam{}
			namen[key] = e
		}
		e.Artiest, e.Titel = cut(artiest, 80), cut(titel, 120)
		e.SpreekArtiest, e.SpreekTitel = cut(argStr(a, "spreek_artiest"), 80), cut(argStr(a, "spreek_titel"), 120)
		if j := argStr(a, "jaar"); len(j) == 4 {
			e.Jaar = j
		}
		e.Gecontroleerd = time.Now().Format("2006-01-02")
		saveNamenLocked()
		cp := *e
		namenMu.Unlock()
		aiBroadcast(mustJSON(map[string]interface{}{"type": "aidj", "action": "names", "key": key, "naam": cp}))
		aiMu.Lock()
		if tr := findAnyTrack(id); tr != nil {
			tr.NaamOK = true
		}
		aiMu.Unlock()
		aiLogAction("namen", fmt.Sprintf("%s → %s - %s", strings.TrimSpace(t.RuweTitel+" "), artiest, titel))
		return "Vastgelegd: " + artiest + " - " + titel + ".", false

	case "weetje":
		txt, bron := argStr(a, "tekst"), argStr(a, "bron")
		aiMu.Lock()
		src, ok := aiLooked[id]
		aiMu.Unlock()
		if !ok {
			return "Zoek dit nummer eerst op met zoek_info (deze ronde); een weetje moet uit die bron komen.", true
		}
		if txt == "" {
			return "Lege tekst.", true
		}
		if len([]rune(txt)) > 140 {
			return "Te lang: maximaal één korte zin (± 15 woorden).", true
		}
		if good, n := factNumbersOK(txt, src); !good {
			return "Het getal " + n + " staat niet in de bron die je opzocht. Gebruik alleen feiten die letterlijk in de bron staan.", true
		}
		namenMu.Lock()
		e := namen[key]
		if e == nil {
			e = &aiNaam{Artiest: t.Artiest, Titel: t.Titel}
			namen[key] = e
		}
		for _, w := range e.Weetjes {
			if strings.EqualFold(w.Tekst, txt) {
				namenMu.Unlock()
				return "Dit weetje staat er al.", false
			}
		}
		if len(e.Weetjes) >= 4 {
			e.Weetjes = e.Weetjes[1:]
		}
		e.Weetjes = append(e.Weetjes, aiWeetje{Tekst: txt, Bron: bron})
		saveNamenLocked()
		cp := *e
		namenMu.Unlock()
		aiBroadcast(mustJSON(map[string]interface{}{"type": "aidj", "action": "names", "key": key, "naam": cp}))
		aiMu.Lock()
		if tr := findAnyTrack(id); tr != nil {
			tr.Weetjes = len(cp.Weetjes)
		}
		aiMu.Unlock()
		aiLogAction("weetje", t.Titel+": "+txt+" ("+bron+")")
		return "Weetje opgeslagen; de DJ vertelt het bij de aan- of afkondiging van dit nummer.", false

	case "quizvraag":
		aiMu.Lock()
		src, ok := aiLooked[id]
		aiMu.Unlock()
		if !ok {
			return "Zoek dit nummer eerst op met zoek_info (deze ronde); de vraag moet uit die bron komen.", true
		}
		vraag := strings.TrimSpace(argStr(a, "vraag"))
		var opties []string
		if raw, ok := a["opties"].([]interface{}); ok {
			for _, o := range raw {
				if s, ok := o.(string); ok && strings.TrimSpace(s) != "" {
					opties = append(opties, strings.TrimSpace(s))
				}
			}
		}
		goed := -1
		switch g := a["goed"].(type) {
		case float64:
			goed = int(g)
		case string:
			fmt.Sscan(g, &goed)
		}
		if vraag == "" || len([]rune(vraag)) > 120 {
			return "Geef een korte vraag (max ±20 woorden).", true
		}
		if len(opties) != 4 {
			return "Geef precies 4 antwoordmogelijkheden.", true
		}
		seen := map[string]bool{}
		for _, o := range opties {
			if len([]rune(o)) > 50 {
				return "Antwoorden moeten kort zijn (max ±6 woorden).", true
			}
			if seen[strings.ToLower(o)] {
				return "De 4 antwoorden moeten verschillend zijn.", true
			}
			seen[strings.ToLower(o)] = true
		}
		if goed < 0 || goed > 3 {
			return "goed moet 0, 1, 2 of 3 zijn (index van het juiste antwoord).", true
		}
		if good, n := factNumbersOK(vraag+" "+opties[goed], src); !good {
			return "Het getal " + n + " (in de vraag of het goede antwoord) staat niet in de bron. Gebruik alleen feiten uit de bron.", true
		}
		namenMu.Lock()
		e := namen[key]
		if e == nil {
			e = &aiNaam{Artiest: t.Artiest, Titel: t.Titel}
			namen[key] = e
		}
		for _, q := range e.Quiz {
			if strings.EqualFold(q.Vraag, vraag) {
				namenMu.Unlock()
				return "Deze vraag staat er al.", false
			}
		}
		if len(e.Quiz) >= 3 {
			e.Quiz = e.Quiz[1:]
		}
		e.Quiz = append(e.Quiz, aiQuiz{Vraag: vraag, Opties: opties, Goed: goed, Bron: argStr(a, "bron")})
		saveNamenLocked()
		cp := *e
		namenMu.Unlock()
		aiBroadcast(mustJSON(map[string]interface{}{"type": "aidj", "action": "names", "key": key, "naam": cp}))
		aiMu.Lock()
		if tr := findAnyTrack(id); tr != nil {
			tr.Quizvragen = len(cp.Quiz)
		}
		aiMu.Unlock()
		aiLogAction("quiz", t.Titel+": "+vraag+" → "+opties[goed])
		return "Quizvraag opgeslagen.", false
	}
	return "onbekende tool", true
}
