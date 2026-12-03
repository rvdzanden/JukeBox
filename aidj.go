package main

// Claude als DJ ("DJ-brein").
//
// De jukebox start op de eigen pc `claude -p` (Claude Code, ingelogd met het
// Claude-abonnement van de gebruiker) en geeft Claude ALLEEN toegang tot een
// kleine MCP-server van de jukebox zelf (/mcp). Daarmee kan Claude het feest
// bekijken, muziek zoeken, de wachtrij beheren en aankondigingen schrijven.
// Ingebouwde Claude Code-tools (bestanden, shell, web) en de andere MCP-servers
// van de gebruiker staan uit. Elke ronde krijgt een eigen geheime sleutel.
//
// De speler (master-pagina) blijft de baas over de wachtrij: hij stuurt steeds
// een momentopname (/aidj/state) en voert de acties uit die via SSE binnenkomen
// ({"type":"aidj",...}). Verzoeknummers van gasten en het huidige nummer zijn
// beschermd.

import (
	"bytes"
	"context"
	"crypto/rand"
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
	"time"
)

// ---------- momentopname van het feest (van de speler) ----------

type aiTrack struct {
	ID         string  `json:"id"`
	Artiest    string  `json:"artiest"`
	Titel      string  `json:"titel"`
	Bron       string  `json:"bron"` // youtube | mp3 | spotify
	VideoID    string  `json:"videoId,omitempty"`
	Src        string  `json:"src,omitempty"`
	Verzoek    string  `json:"verzoek_van,omitempty"`
	BPM        float64 `json:"bpm,omitempty"`
	Gespeeld   bool    `json:"al_gespeeld,omitempty"`
	HeeftAK    bool    `json:"heeft_aankondiging,omitempty"`
	RuweTitel  string  `json:"ruwe_titel,omitempty"` // zoals op YouTube/in de bestandsnaam
	Kanaal     string  `json:"kanaal,omitempty"`
	NaamOK     bool    `json:"naam_gecontroleerd,omitempty"`
	Weetjes    int     `json:"weetjes,omitempty"`
	Quizvragen int     `json:"quizvragen,omitempty"`
}

type aiState struct {
	Tijd            string                 `json:"tijd"`
	Feest           string                 `json:"feest"`
	Opdracht        string                 `json:"opdracht_organisator"`
	Huidig          *aiTrack               `json:"nu"`
	Wachtrij        []aiTrack              `json:"wachtrij"`
	Recent          []aiTrack              `json:"recent_gespeeld"`
	Gedraaid        int                    `json:"aantal_gedraaid"`
	LiveBPM         float64                `json:"live_bpm,omitempty"`
	Extra           map[string]string      `json:"extra,omitempty"`
	AlleIDs         []string               `json:"-"`
	AlleVids        []string               `json:"bekende_videoIds,omitempty"`
	Totaal          int                    `json:"nummers_in_lijst"`
	Shuffle         bool                   `json:"shuffle"`
	Verzoeken       int                    `json:"open_verzoeken,omitempty"`
	Ongecontroleerd []aiTrack              `json:"ongecontroleerd,omitempty"` // namen die nog nagekeken moeten worden
	Avond           map[string]interface{} `json:"avond,omitempty"`           // opbouw van de avond (fase, tijden, afsluiter)
	Stemming        map[string]interface{} `json:"stemming,omitempty"`        // reacties/skips per nummer
}

var (
	aiMu      sync.Mutex
	aiSt      *aiState
	aiStAt    time.Time
	aiRunning bool
	aiToken   string
	aiMode    string // aankondigen | ordenen | volledig
	aiAdds    int    // toevoegingen in deze ronde
	aiNames   bool   // namen nakijken
	aiFacts   string // uit | soms | vaak
	aiQuizOn  bool   // quizvragen laten maken
	aiLast    = map[string]interface{}{}
	aiLog     []map[string]interface{}
	aiLogin   = map[string]interface{}{}
	aiLoginAt time.Time
)

func aiLogAction(kind, text string) {
	aiMu.Lock()
	aiLog = append(aiLog, map[string]interface{}{"t": time.Now().Format("15:04:05"), "soort": kind, "tekst": text})
	if len(aiLog) > 40 {
		aiLog = aiLog[len(aiLog)-40:]
	}
	aiMu.Unlock()
}

func handleAiState(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(r) {
		http.Error(w, "forbidden", 403)
		return
	}
	var st aiState
	b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if json.Unmarshal(b, &st) != nil {
		http.Error(w, "bad", 400)
		return
	}
	aiMu.Lock()
	aiSt, aiStAt = &st, time.Now()
	aiMu.Unlock()
	jsonOut(w, map[string]bool{"ok": true})
}

// ---------- Claude Code vinden en inlogstatus ----------

func claudeBin() string {
	if p, err := exec.LookPath("claude"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	for _, c := range []string{
		filepath.Join(home, ".local", "bin", "claude.exe"),
		filepath.Join(home, ".local", "bin", "claude"),
		filepath.Join(home, "AppData", "Roaming", "npm", "claude.cmd"),
	} {
		if fileExists(c) {
			return c
		}
	}
	return ""
}

func claudeEnv() []string {
	env := []string{}
	for _, e := range os.Environ() {
		// nooit per ongeluk via een API-sleutel betalen: de DJ draait op het abonnement
		if strings.HasPrefix(strings.ToUpper(e), "ANTHROPIC_API_KEY=") {
			continue
		}
		env = append(env, e)
	}
	return env
}

// claudeLogin controleert (max. 1x per 2 min) of Claude Code is ingelogd.
func claudeLogin(force bool) map[string]interface{} {
	aiMu.Lock()
	if !force && time.Since(aiLoginAt) < 2*time.Minute && len(aiLogin) > 0 {
		out := aiLogin
		aiMu.Unlock()
		return out
	}
	aiMu.Unlock()
	res := map[string]interface{}{"found": false}
	bin := claudeBin()
	if bin != "" {
		res["found"] = true
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, "auth", "status")
		cmd.Env = claudeEnv()
		cmd.Stdin = strings.NewReader("")
		out, _ := cmd.Output()
		var j map[string]interface{}
		if json.Unmarshal(out, &j) == nil {
			res["loggedIn"] = j["loggedIn"]
			res["subscription"] = j["subscriptionType"]
			res["authMethod"] = j["authMethod"]
		}
	}
	aiMu.Lock()
	aiLogin, aiLoginAt = res, time.Now()
	aiMu.Unlock()
	return res
}

// ---------- een DJ-ronde ----------

type aiRunReq struct {
	Reason  string `json:"reason"`
	Model   string `json:"model"`
	Mode    string `json:"mode"`
	Brief   string `json:"brief"`
	Namen   bool   `json:"namen"`
	Weetjes string `json:"weetjes"`
	Taak    string `json:"taak"` // "" = gewone ronde, "namen" = alleen namen nakijken
	Quiz    bool   `json:"quiz"`
}

func aiToolsFor(mode string) []string {
	t := []string{"bekijk_feest", "kondig_aan"}
	if aiNames || (aiFacts != "" && aiFacts != "uit") || aiQuizOn {
		t = append(t, "zoek_info", "zet_namen")
	}
	if aiQuizOn {
		t = append(t, "quizvraag")
	}
	if aiFacts == "soms" || aiFacts == "vaak" {
		t = append(t, "weetje")
	}
	if mode == "namen" {
		return t
	}
	if mode == "ordenen" || mode == "volledig" {
		t = append(t, "verplaats")
	}
	if mode == "volledig" {
		t = append(t, "zoek_muziek", "voeg_toe", "verwijder")
	}
	return t
}

const aiSystem = `Je bent de DJ van een feest in Nederland en beheert de muziek via de jukebox-tools.
Werkwijze voor elke ronde:
1. Roep altijd eerst bekijk_feest aan.
2. Zorg dat de komende nummers lekker op elkaar aansluiten (sfeer, tempo, het moment van de avond) en passen bij de opdracht van de organisator.
3. Schrijf voor de eerstvolgende 1 à 2 nummers zonder aankondiging een aankondiging met kondig_aan: maximaal 2 korte zinnen, Nederlands, spreektaal, enthousiast maar niet overdreven, geen emoji of hashtags. Zet titels en artiestennamen tussen « en » (zonder spaties erbinnen). Varieer: niet steeds hetzelfde openingswoord.
%s
Als bekijk_feest een 'avond' geeft, volg dan de fase:
- opwarmen: bekende, gezellige nummers met middelhoge energie, nog niet te hard;
- opbouw naar de piek: tempo en energie stap voor stap omhoog;
- piek: de grootste dansers en meezingers;
- afbouw: nog feestelijk maar iets rustiger, veel meezingers;
- afsluiter: zorg dat het afsluitnummer (avond.afsluiter) als laatste klinkt rond de eindtijd. Zet het als het nog niet gespeeld is tijdig vooraan (als volledige DJ: zoek en voeg het toe als het niet in de lijst staat) en kondig het aan als het laatste nummer van de avond. Speel het afsluitnummer niet eerder.
Als bekijk_feest 'stemming' geeft: nummers die weggestemd of vroeg overgeslagen zijn, wijzen op wat níet werkt (minder van die stijl/dat tempo); veel reacties op wat wél werkt. Noem deze cijfers niet in je aankondigingen.
Vaste regels:
- Verzoeknummers van gasten (verzoek_van gevuld) nooit verwijderen of naar achteren schuiven; noem de naam van de gast in de aankondiging.
- Het huidige nummer niet aanraken. Geen nummers die al gespeeld zijn of al in de lijst staan.
- Geen expliciete of kwetsende teksten; het is een familiefeest tenzij de opdracht anders zegt.
Sluit af met één korte zin (Nederlands) over wat je deze ronde gedaan hebt.`

const aiSystemNames = `
Namen nakijken (titels van YouTube en bestandsnamen zijn vaak rommelig):
- Kijk elke ronde de eerstvolgende 2 à 3 nummers na waarbij naam_gecontroleerd ontbreekt (wachtrij eerst, daarna 'ongecontroleerd'). Gebruik ruwe_titel en kanaal om te zien wat het echt is.
- Roep zoek_info aan met je beste gok van artiest en titel. Kies de treffer die klopt (MusicBrainz/Wikipedia) en leg die vast met zet_namen: de officiële schrijfwijze, zonder toevoegingen als "Official Video", "Remastered", "Lyrics" of "HD".
- Vul spreek_artiest/spreek_titel alleen in als een Nederlandse voorleesstem het anders verkeerd zegt (afkortingen, rare spelling, tekens, cijfers): schrijf het zoals je het uitspreekt, bijv. "AC/DC" -> "ee see dee see", "P!nk" -> "Pink", "Måneskin" -> "Moneskin".
- Vind je niets betrouwbaars, leg dan je beste opgeschoonde versie van de ruwe titel vast.
- Gebruik in je aankondigingen altijd de opgeschoonde namen; staat er bij een nummer 'uitspraak', schrijf de namen dan zo.`

const aiSystemNamesOnly = `Je helpt de DJ-stem van een feest-jukebox. Je taak deze ronde is alleen namen nakijken. Roep eerst bekijk_feest aan. Werk zoveel mogelijk nummers af (maximaal 12). Sluit af met één korte zin (Nederlands) over wat je gedaan hebt.
`

const aiSystemQuiz = `
Muziekquiz (gasten spelen mee op hun telefoon):
- Maak met de tool quizvraag per ronde hooguit 2 meerkeuzevragen, voor nummers in de wachtrij waarvoor quizvragen nog 0 is en die je deze ronde met zoek_info hebt opgezocht.
- De vraag gaat over het nummer en moet met de bron te beantwoorden zijn: bijv. "Hoe lang stond «Radar Love» op 1 in de Top 40?", "In welk land had dit nummer zijn grootste hit?", "Van welk album komt «So What»?". Vraag NIET naar de artiest, de titel of het jaar (die vragen maakt de jukebox zelf).
- Precies 4 korte antwoorden; één is goed volgens de bron, de andere 3 zijn geloofwaardig maar volgens de bron fout. Geef bij goed de index (0-3) van het juiste antwoord. Getallen in cijfers.
- Bron: "wikipedia" of "musicbrainz". Twijfel je, maak dan geen vraag.`

const aiSystemFacts = `
Weetjes (de DJ vertelt ze bij de aankondiging of de afkondiging van het nummer, nooit midden in het nummer):
- Leg met de tool weetje een weetje vast voor %s. Alleen voor nummers in de wachtrij waarvoor weetjes nog 0 is.
- Het weetje moet LETTERLIJK in het resultaat van zoek_info voor dat nummer staan (Wikipedia/MusicBrainz) — nooit iets uit je eigen geheugen. Controleer dat het artikel echt over dít nummer van déze artiest gaat.
- Eén korte zin, hooguit 15 woorden, in spreektaal, die op zichzelf staat en de titel tussen « » noemt (hij kan vóór of ná het nummer klinken; dus niet "dit nummer"), bijv. "«Radar Love» stond in 1973 3 weken op 1 in de Top 40." Zet het weetje dus NIET ook in je aankondiging; schrijf getallen in cijfers. Mooi zijn: hoogste positie en aantal weken in de Nederlandse Top 40, het jaar, een opvallend record. Vermijd saaie feiten (labels, producers, albumnamen).
- Let op: een hitnotering kan bij een heruitgave, remix of cover van iemand anders horen. Controleer dat het om déze uitvoering gaat en noem het jaar erbij als de notering niet uit het jaar van uitgave is (bijv. "stond in 2004 2 weken op 1").
- Geef bij bron "wikipedia" of "musicbrainz" op.`

const aiSystemFull = `
Als volledige DJ mag je ook zoeken en toevoegen:
- Houd minstens 6 nummers in de wachtrij die nog niet gespeeld zijn; voeg per ronde hooguit 3 nummers toe.
- Kies bij zoek_muziek de officiële versie (geen live, cover, karaoke, lyrics- of 1-uur-versies tenzij gevraagd).
- Voeg alleen nummers toe die echt bij het moment en de opdracht passen; liever niets dan iets geks.`

func handleAiRun(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(r) {
		http.Error(w, "forbidden", 403)
		return
	}
	var req aiRunReq
	b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	json.Unmarshal(b, &req)
	aiMu.Lock()
	if aiRunning {
		aiMu.Unlock()
		jsonOut(w, map[string]interface{}{"started": false, "reason": "er loopt al een ronde"})
		return
	}
	aiRunning = true
	aiMu.Unlock()
	go aiRun(req)
	jsonOut(w, map[string]interface{}{"started": true})
}

func aiRun(req aiRunReq) {
	t0 := time.Now()
	res := map[string]interface{}{"at": t0.Format("15:04:05"), "reason": req.Reason}
	defer func() {
		aiMu.Lock()
		aiRunning, aiToken = false, ""
		res["durMs"] = time.Since(t0).Milliseconds()
		aiLast = res
		aiMu.Unlock()
		aiBroadcast(mustJSON(map[string]interface{}{"type": "aidj", "action": "done", "summary": res["summary"], "error": res["error"]}))
	}()
	bin := claudeBin()
	if bin == "" {
		res["error"] = "Claude Code (claude) niet gevonden op deze pc"
		return
	}
	mode := req.Mode
	if mode != "aankondigen" && mode != "volledig" {
		mode = "ordenen"
	}
	model := req.Model
	if model != "sonnet" && model != "opus" {
		model = "haiku"
	}
	tok := make([]byte, 16)
	rand.Read(tok)
	aiMu.Lock()
	aiToken, aiMode, aiAdds = hex.EncodeToString(tok), mode, 0
	aiNames, aiFacts, aiQuizOn = req.Namen, req.Weetjes, req.Quiz
	if aiFacts != "soms" && aiFacts != "vaak" {
		aiFacts = "uit"
	}
	aiLooked = map[string]string{}
	if req.Taak == "namen" {
		aiMode, mode = "namen", "namen"
		aiNames = true
	}
	tokStr := aiToken
	aiMu.Unlock()

	dir := filepath.Join(os.TempDir(), "jukebox-dj")
	os.MkdirAll(dir, 0755)
	port := 8765
	if serverPortVal > 0 {
		port = serverPortVal
	}
	cfg := map[string]interface{}{"mcpServers": map[string]interface{}{"jukebox": map[string]interface{}{
		"type": "http", "url": fmt.Sprintf("http://127.0.0.1:%d/mcp", port),
		"headers": map[string]string{"Authorization": "Bearer " + tokStr},
	}}}
	cfgPath := filepath.Join(dir, "mcp.json")
	cb, _ := json.Marshal(cfg)
	os.WriteFile(cfgPath, cb, 0600)
	defer os.Remove(cfgPath)

	tools := aiToolsFor(mode)
	allowed := make([]string, len(tools))
	for i, t := range tools {
		allowed[i] = "mcp__jukebox__" + t
	}
	facts := "Noem in aankondigingen GEEN jaartallen, decennia, hitlijsten of andere weetjes over nummers of artiesten (die kloppen vaak niet). Praat over de sfeer, het feest, het tijdstip, de gasten en de overgang tussen nummers."
	if model != "haiku" {
		facts = "Noem alleen feiten (jaartallen, weetjes) waar je volkomen zeker van bent; twijfel je, laat het weg en praat over de sfeer, het feest en het moment."
	}
	if aiFacts != "uit" {
		facts = "Noem in aankondigingen GEEN jaartallen, hitlijsten of weetjes uit je eigen geheugen (die kloppen vaak niet). Weetjes gaan alleen via de tool weetje (zie hieronder)."
	}
	sys := fmt.Sprintf(aiSystem, facts)
	if aiNames || aiFacts != "uit" || aiQuizOn {
		sys += aiSystemNames
	}
	if aiQuizOn && mode != "namen" {
		sys += aiSystemQuiz
	}
	if aiFacts != "uit" {
		freq := "ongeveer 1 op de 3 nummers, alleen als er echt iets leuks te vertellen is"
		if aiFacts == "vaak" {
			freq = "de meeste nummers, als de bron iets leuks oplevert"
		}
		sys += fmt.Sprintf(aiSystemFacts, freq)
	}
	if mode == "namen" {
		sys = aiSystemNamesOnly + aiSystemNames
	} else if mode == "volledig" {
		sys += aiSystemFull
	} else if mode == "aankondigen" {
		sys += "\nJe mag deze ronde alleen aankondigen; de volgorde blijft zoals hij is."
	}
	if strings.TrimSpace(req.Brief) != "" {
		sys += "\nOpdracht van de organisator: " + strings.TrimSpace(req.Brief)
	}
	prompt := fmt.Sprintf("Aanleiding: %s. Het is nu %s. Doe je DJ-ronde.", req.Reason, time.Now().Format("15:04"))
	if mode == "namen" {
		prompt = "Kijk de namen na van de nummers in 'ongecontroleerd' (en de wachtrij waar naam_gecontroleerd ontbreekt)."
	}

	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-p", prompt,
		"--model", model,
		"--system-prompt", sys,
		"--tools", "",
		"--strict-mcp-config", "--mcp-config", cfgPath,
		"--allowedTools", strings.Join(allowed, ","),
		"--no-session-persistence",
		"--output-format", "json")
	cmd.Dir = dir
	cmd.Env = claudeEnv()
	cmd.Stdin = strings.NewReader("")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	var j struct {
		Result   string  `json:"result"`
		IsError  bool    `json:"is_error"`
		APIErr   *int    `json:"api_error_status"`
		Turns    int     `json:"num_turns"`
		CostUSD  float64 `json:"total_cost_usd"`
		Duration int     `json:"duration_ms"`
	}
	if json.Unmarshal(out, &j) != nil {
		msg := strings.TrimSpace(stderr.String())
		if ctx.Err() != nil {
			msg = "ronde duurde te lang (meer dan 4 minuten) en is afgebroken"
		} else if msg == "" && err != nil {
			msg = err.Error()
		}
		if len(msg) > 300 {
			msg = msg[:300]
		}
		res["error"] = msg
		aiLogAction("fout", msg)
		return
	}
	res["turns"] = j.Turns
	res["model"] = model
	res["mode"] = mode
	if j.IsError {
		msg := j.Result
		if j.APIErr != nil && *j.APIErr == 401 {
			msg = "niet (meer) ingelogd bij Claude Code — open een terminal, typ claude en daarna /login"
			aiMu.Lock()
			aiLoginAt = time.Time{}
			aiMu.Unlock()
		}
		res["error"] = msg
		aiLogAction("fout", msg)
		return
	}
	res["summary"] = strings.TrimSpace(j.Result)
	aiLogAction("ronde", strings.TrimSpace(j.Result))
}

var serverPortVal int

// broadcastFn wordt in main gezet (SSE naar alle schermen).
var broadcastFn func(string)

func aiBroadcast(m string) {
	if broadcastFn != nil {
		broadcastFn(m)
	}
}

func mustJSON(v interface{}) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func handleAiStatus(w http.ResponseWriter, r *http.Request) {
	login := claudeLogin(r.URL.Query().Get("check") == "1")
	aiMu.Lock()
	defer aiMu.Unlock()
	logCopy := append([]map[string]interface{}{}, aiLog...)
	jsonOut(w, map[string]interface{}{
		"claude": login, "running": aiRunning, "last": aiLast, "log": logCopy,
		"stateAge": int(time.Since(aiStAt).Seconds()),
	})
}

// ---------- MCP-server (JSON-RPC over HTTP) ----------

type rpcReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func aiToolDefs() map[string]map[string]interface{} {
	str := func(d string) map[string]interface{} {
		return map[string]interface{}{"type": "string", "description": d}
	}
	num := func(d string) map[string]interface{} {
		return map[string]interface{}{"type": "integer", "description": d}
	}
	obj := func(props map[string]interface{}, req ...string) map[string]interface{} {
		o := map[string]interface{}{"type": "object", "properties": props}
		if len(req) > 0 {
			o["required"] = req
		}
		return o
	}
	return map[string]map[string]interface{}{
		"bekijk_feest": {"description": "Bekijk het feest: het huidige nummer, de wachtrij (in afspeelvolgorde, met id's), recent gespeelde nummers, tijd, feestnaam, opdracht van de organisator en het live tempo.",
			"inputSchema": obj(map[string]interface{}{})},
		"kondig_aan": {"description": "Leg de aankondiging vast die de DJ-stem uitspreekt zodra dit nummer begint. Max 2 korte zinnen; titels/artiesten tussen « ».",
			"inputSchema": obj(map[string]interface{}{"id": str("id van het nummer uit de wachtrij"), "tekst": str("de aankondiging")}, "id", "tekst")},
		"zoek_info": {"description": "Zoek een nummer op in MusicBrainz en Wikipedia (NL, anders EN). Geeft de officiële artiest/titel, het jaar, en uit Wikipedia de inleiding en de hitnoteringen. Nodig voor zet_namen en weetje.",
			"inputSchema": obj(map[string]interface{}{"id": str("id van het nummer (uit nu, wachtrij of ongecontroleerd)"), "artiest": str("je beste gok van de artiest"), "titel": str("je beste gok van de titel, zonder 'Official Video' e.d.")}, "id", "titel")},
		"zet_namen": {"description": "Leg de juiste artiest en titel vast (en eventueel hoe de stem ze moet uitspreken). Wordt bewaard en voortaan gebruikt.",
			"inputSchema": obj(map[string]interface{}{"id": str("id van het nummer"), "artiest": str("officiële artiest"), "titel": str("officiële titel"),
				"spreek_artiest": str("alleen invullen als de uitspraak anders is dan de schrijfwijze"), "spreek_titel": str("idem voor de titel"),
				"jaar": str("jaar van uitgave (4 cijfers), alleen als de bron het zegt")}, "id", "artiest", "titel")},
		"weetje": {"description": "Leg een kort weetje over een nummer vast (uit de bron van zoek_info, deze ronde opgezocht). De DJ vertelt het bij de aan- of afkondiging.",
			"inputSchema": obj(map[string]interface{}{"id": str("id van het nummer"), "tekst": str("één korte zin, max ±15 woorden, getallen in cijfers"), "bron": str("wikipedia of musicbrainz")}, "id", "tekst", "bron")},
		"quizvraag": {"description": "Leg een meerkeuzevraag over een nummer vast voor de muziekquiz (uit de bron van zoek_info, deze ronde opgezocht).",
			"inputSchema": map[string]interface{}{"type": "object", "properties": map[string]interface{}{
				"id": str("id van het nummer"), "vraag": str("korte vraag, max ±20 woorden"),
				"opties": map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}, "minItems": 4, "maxItems": 4, "description": "precies 4 korte antwoorden"},
				"goed":   map[string]interface{}{"type": "integer", "minimum": 0, "maximum": 3, "description": "index van het juiste antwoord"},
				"bron":   str("wikipedia of musicbrainz")}, "required": []string{"id", "vraag", "opties", "goed", "bron"}}},
		"verplaats": {"description": "Verplaats een nummer in de wachtrij. positie 1 = direct na het huidige nummer.",
			"inputSchema": obj(map[string]interface{}{"id": str("id van het nummer"), "positie": num("nieuwe plek in de wachtrij, 1 = als eerstvolgende")}, "id", "positie")},
		"zoek_muziek": {"description": "Zoek nummers op YouTube en in de eigen mp3-map. Geeft kandidaten met videoId of mp3-pad.",
			"inputSchema": obj(map[string]interface{}{"zoekterm": str("bijv. 'Golden Earring Radar Love' of 'Snollebollekes Links Rechts'")}, "zoekterm")},
		"voeg_toe": {"description": "Voeg een nummer toe aan de wachtrij (gebruik een videoId of mp3 uit zoek_muziek).",
			"inputSchema": obj(map[string]interface{}{
				"videoId": str("YouTube videoId (11 tekens), of leeg bij mp3"),
				"mp3":     str("pad van een mp3 uit zoek_muziek, of leeg"),
				"artiest": str("artiest"), "titel": str("titel (zonder 'Official Video' e.d.)"),
				"positie": num("plek in de wachtrij, 1 = direct na het huidige nummer"),
				"reden":   str("korte reden (voor het logboek)")}, "artiest", "titel", "positie")},
		"verwijder": {"description": "Haal een (niet door een gast gevraagd) nummer uit de wachtrij.",
			"inputSchema": obj(map[string]interface{}{"id": str("id van het nummer"), "reden": str("korte reden")}, "id")},
	}
}

func handleMCP(w http.ResponseWriter, r *http.Request) {
	if !isLoopback(r) {
		http.Error(w, "forbidden", 403)
		return
	}
	aiMu.Lock()
	tok, mode := aiToken, aiMode
	aiMu.Unlock()
	if tok == "" || r.Header.Get("Authorization") != "Bearer "+tok {
		http.Error(w, "unauthorized", 401)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", 405)
		return
	}
	b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	var req rpcReq
	if json.Unmarshal(b, &req) != nil {
		http.Error(w, "bad json", 400)
		return
	}
	if len(req.ID) == 0 { // notificatie (bv. notifications/initialized)
		w.WriteHeader(202)
		return
	}
	reply := func(result interface{}) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(req.Params, &p)
		if p.ProtocolVersion == "" {
			p.ProtocolVersion = "2025-06-18"
		}
		reply(map[string]interface{}{"protocolVersion": p.ProtocolVersion,
			"capabilities": map[string]interface{}{"tools": map[string]interface{}{}},
			"serverInfo":   map[string]string{"name": "jukebox", "version": "1.0"}})
	case "ping":
		reply(map[string]interface{}{})
	case "tools/list":
		defs := aiToolDefs()
		list := []map[string]interface{}{}
		for _, name := range aiToolsFor(mode) {
			d := defs[name]
			list = append(list, map[string]interface{}{"name": name, "description": d["description"], "inputSchema": d["inputSchema"]})
		}
		reply(map[string]interface{}{"tools": list})
	case "tools/call":
		var p struct {
			Name string                 `json:"name"`
			Args map[string]interface{} `json:"arguments"`
		}
		json.Unmarshal(req.Params, &p)
		allowed := false
		for _, n := range aiToolsFor(mode) {
			if n == p.Name {
				allowed = true
			}
		}
		var text string
		var isErr bool
		if !allowed {
			text, isErr = "deze tool is in deze modus niet toegestaan", true
		} else {
			text, isErr = aiCallTool(p.Name, p.Args)
		}
		reply(map[string]interface{}{"content": []map[string]string{{"type": "text", "text": text}}, "isError": isErr})
	default:
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"jsonrpc": "2.0", "id": req.ID,
			"error": map[string]interface{}{"code": -32601, "message": "method not found"}})
	}
}

func argStr(a map[string]interface{}, k string) string {
	if v, ok := a[k]; ok && v != nil {
		switch x := v.(type) {
		case string:
			return strings.TrimSpace(x)
		case float64:
			return strconv.FormatFloat(x, 'f', -1, 64)
		}
	}
	return ""
}

func argInt(a map[string]interface{}, k string, def int) int {
	if v, ok := a[k]; ok {
		switch x := v.(type) {
		case float64:
			return int(x)
		case string:
			if n, err := strconv.Atoi(strings.TrimSpace(x)); err == nil {
				return n
			}
		}
	}
	return def
}

// findQueued zoekt een nummer in de wachtrij van de laatste momentopname.
func findQueued(id string) (*aiTrack, int) {
	if aiSt == nil {
		return nil, -1
	}
	for i := range aiSt.Wachtrij {
		if aiSt.Wachtrij[i].ID == id {
			return &aiSt.Wachtrij[i], i
		}
	}
	return nil, -1
}

func aiCallTool(name string, a map[string]interface{}) (string, bool) {
	aiMu.Lock()
	st, age := aiSt, time.Since(aiStAt)
	aiMu.Unlock()
	if st == nil || age > 90*time.Second {
		return "Het jukebox-scherm is niet actief (geen recente gegevens). Probeer het later opnieuw.", true
	}
	switch name {
	case "zoek_info", "zet_namen", "weetje", "quizvraag":
		return aiCallNameTool(name, a)
	case "bekijk_feest":
		b, _ := json.MarshalIndent(st, "", " ")
		return string(b), false

	case "kondig_aan":
		id, txt := argStr(a, "id"), argStr(a, "tekst")
		aiMu.Lock()
		tr, _ := findQueued(id)
		isCur := st.Huidig != nil && st.Huidig.ID == id
		aiMu.Unlock()
		if tr == nil {
			if isCur {
				return "Dit nummer speelt al; kondig een nummer uit de wachtrij aan.", true
			}
			return "Onbekend id; gebruik een id uit de wachtrij van bekijk_feest.", true
		}
		if txt == "" {
			return "Lege tekst.", true
		}
		if r := []rune(txt); len(r) > 320 {
			txt = string(r[:320])
		}
		aiBroadcast(mustJSON(map[string]interface{}{"type": "aidj", "action": "announce", "id": id, "text": txt}))
		aiMu.Lock()
		tr.HeeftAK = true
		aiMu.Unlock()
		aiLogAction("aankondiging", tr.Titel+": "+txt)
		return "Aankondiging vastgelegd voor " + tr.Titel + ".", false

	case "verplaats":
		id, pos := argStr(a, "id"), argInt(a, "positie", 1)
		aiMu.Lock()
		tr, cur := findQueued(id)
		var title, req string
		if tr != nil {
			title, req = tr.Titel, tr.Verzoek
		}
		aiMu.Unlock()
		if tr == nil {
			return "Onbekend id (of het nummer speelt al).", true
		}
		if pos < 1 {
			pos = 1
		}
		if req != "" && pos-1 > cur {
			return "Dit is een verzoeknummer van " + req + "; dat mag niet naar achteren.", true
		}
		aiBroadcast(mustJSON(map[string]interface{}{"type": "aidj", "action": "move", "id": id, "pos": pos}))
		aiLogAction("verplaatst", fmt.Sprintf("%s → plek %d", title, pos))
		aiMu.Lock()
		if aiSt != nil { // momentopname bijwerken zodat volgende aanroepen kloppen
			q := aiSt.Wachtrij
			if cur >= 0 && cur < len(q) {
				t := q[cur]
				q = append(q[:cur], q[cur+1:]...)
				p := min(pos-1, len(q))
				q = append(q[:p], append([]aiTrack{t}, q[p:]...)...)
				aiSt.Wachtrij = q
			}
		}
		aiMu.Unlock()
		return fmt.Sprintf("%s staat nu op plek %d.", title, pos), false

	case "verwijder":
		id := argStr(a, "id")
		aiMu.Lock()
		tr, cur := findQueued(id)
		var title, req string
		if tr != nil {
			title, req = tr.Titel, tr.Verzoek
		}
		aiMu.Unlock()
		if tr == nil {
			return "Onbekend id (of het nummer speelt al).", true
		}
		if req != "" {
			return "Dit is een verzoeknummer van " + req + "; dat blijft staan.", true
		}
		aiBroadcast(mustJSON(map[string]interface{}{"type": "aidj", "action": "remove", "id": id}))
		aiLogAction("verwijderd", title+" ("+argStr(a, "reden")+")")
		aiMu.Lock()
		if aiSt != nil && cur >= 0 && cur < len(aiSt.Wachtrij) {
			aiSt.Wachtrij = append(aiSt.Wachtrij[:cur], aiSt.Wachtrij[cur+1:]...)
		}
		aiMu.Unlock()
		return title + " is uit de wachtrij gehaald.", false

	case "zoek_muziek":
		q := argStr(a, "zoekterm")
		if q == "" {
			return "Geef een zoekterm.", true
		}
		type cand struct {
			Bron    string `json:"bron"`
			VideoID string `json:"videoId,omitempty"`
			MP3     string `json:"mp3,omitempty"`
			Titel   string `json:"titel"`
			Bekend  bool   `json:"staat_al_in_lijst,omitempty"`
		}
		known := map[string]bool{}
		for _, v := range st.AlleVids {
			known[v] = true
		}
		out := []cand{}
		// eigen mp3's eerst (geen internet nodig, eigen keuze van de organisator)
		words := strings.Fields(strings.ToLower(q))
		filepath.Walk(filepath.Join(root, "muziek"), func(p string, fi os.FileInfo, err error) error {
			if err != nil || fi == nil || fi.IsDir() || len(out) >= 5 {
				return nil
			}
			n := strings.ToLower(fi.Name())
			if !strings.HasSuffix(n, ".mp3") && !strings.HasSuffix(n, ".m4a") && !strings.HasSuffix(n, ".flac") && !strings.HasSuffix(n, ".ogg") && !strings.HasSuffix(n, ".wav") {
				return nil
			}
			hit := 0
			for _, wd := range words {
				if strings.Contains(n, wd) {
					hit++
				}
			}
			if hit == len(words) || (len(words) > 2 && hit >= len(words)-1) {
				rel, _ := filepath.Rel(root, p)
				rel = filepath.ToSlash(rel)
				out = append(out, cand{Bron: "mp3", MP3: rel, Titel: strings.TrimSuffix(fi.Name(), filepath.Ext(fi.Name())), Bekend: known[rel]})
			}
			return nil
		})
		for _, v := range ytSearch(q, 6) {
			out = append(out, cand{Bron: "youtube", VideoID: v["videoId"], Titel: v["title"], Bekend: known[v["videoId"]]})
		}
		if len(out) == 0 {
			return "Niets gevonden (geen internet?). Probeer een andere zoekterm.", false
		}
		b, _ := json.MarshalIndent(out, "", " ")
		return string(b), false

	case "voeg_toe":
		aiMu.Lock()
		adds := aiAdds
		aiMu.Unlock()
		if adds >= 3 {
			return "Maximaal 3 toevoegingen per ronde.", true
		}
		vid, mp3 := argStr(a, "videoId"), argStr(a, "mp3")
		artiest, titel, pos := argStr(a, "artiest"), argStr(a, "titel"), argInt(a, "positie", 99)
		if vid == "" && mp3 == "" {
			return "Geef een videoId of mp3 uit zoek_muziek.", true
		}
		if vid != "" && len(vid) != 11 {
			return "Ongeldig videoId.", true
		}
		if mp3 != "" {
			clean := filepath.Clean(filepath.FromSlash(mp3))
			if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) || !fileExists(filepath.Join(root, clean)) {
				return "Dat mp3-bestand bestaat niet.", true
			}
			mp3 = filepath.ToSlash(clean)
		}
		for _, k := range st.AlleVids {
			if (vid != "" && k == vid) || (mp3 != "" && k == mp3) {
				return "Dit nummer staat al in de lijst.", true
			}
		}
		if pos < 1 {
			pos = 1
		}
		id := fmt.Sprintf("ai%d", time.Now().UnixNano())
		tr := map[string]interface{}{"id": id, "artist": artiest, "title": titel, "aiDj": true}
		if mp3 != "" {
			tr["type"], tr["src"] = "mp3", mp3
		} else {
			tr["videoId"] = vid
		}
		aiBroadcast(mustJSON(map[string]interface{}{"type": "aidj", "action": "add", "track": tr, "pos": pos}))
		aiMu.Lock()
		aiAdds++
		if aiSt != nil {
			aiSt.AlleVids = append(aiSt.AlleVids, vid+mp3)
			n := aiTrack{ID: id, Artiest: artiest, Titel: titel, VideoID: vid, Src: mp3}
			q := aiSt.Wachtrij
			p := min(pos-1, len(q))
			aiSt.Wachtrij = append(q[:p], append([]aiTrack{n}, q[p:]...)...)
		}
		aiMu.Unlock()
		aiLogAction("toegevoegd", fmt.Sprintf("%s - %s (plek %d) %s", artiest, titel, pos, argStr(a, "reden")))
		return fmt.Sprintf("%s - %s toegevoegd op plek %d (id %s). Je kunt er nu een aankondiging voor schrijven.", artiest, titel, pos, id), false
	}
	return "onbekende tool", true
}
