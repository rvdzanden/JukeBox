package main

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var root string
var saveMu sync.Mutex

type reqItem struct {
	ID     string          `json:"id"`
	Track  json.RawMessage `json:"track"`
	Name   string          `json:"name"`
	Votes  int             `json:"votes"`
	Cid    string          `json:"cid"`
	IP     string          `json:"ip"`
	voters map[string]bool
}

var reqMu sync.Mutex
var reqBoard = []*reqItem{}
var blockMu sync.Mutex
var blocked = map[string]bool{}

//go:embed assets/index.html
var embIndex []byte

//go:embed assets/remote.html
var embRemote []byte

//go:embed assets/verzoek.html
var embVerzoek []byte

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}
func isLoopback(r *http.Request) bool {
	ip := net.ParseIP(clientIP(r))
	return ip != nil && ip.IsLoopback()
}
func adminPass() string {
	b, err := os.ReadFile(filepath.Join(root, "admin.txt"))
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "#") {
			return l
		}
	}
	return ""
}
func isAdmin(r *http.Request) bool {
	pw := adminPass()
	if pw == "" {
		return true
	}
	if isLoopback(r) {
		return true
	}
	return r.Header.Get("X-Admin") == pw
}
func loadBlocked() {
	blockMu.Lock()
	defer blockMu.Unlock()
	blocked = map[string]bool{}
	if b, err := os.ReadFile(filepath.Join(root, "blocklist.txt")); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			l = strings.TrimSpace(l)
			if l != "" && !strings.HasPrefix(l, "#") {
				blocked[l] = true
			}
		}
	}
}
func isBlockedKey(keys ...string) bool {
	blockMu.Lock()
	defer blockMu.Unlock()
	for _, k := range keys {
		if k != "" && blocked[k] {
			return true
		}
	}
	return false
}
func addBlock(keys ...string) {
	blockMu.Lock()
	for _, k := range keys {
		if k != "" {
			blocked[k] = true
		}
	}
	var lines []string
	for k := range blocked {
		lines = append(lines, k)
	}
	blockMu.Unlock()
	os.WriteFile(filepath.Join(root, "blocklist.txt"), []byte(strings.Join(lines, "\n")+"\n"), 0644)
}
func ensureFile(name string, data []byte) {
	p := filepath.Join(root, name)
	if _, err := os.Stat(p); os.IsNotExist(err) {
		os.WriteFile(p, data, 0644)
	}
}

func ensureDir(name, readme string) {
	p := filepath.Join(root, name)
	if _, err := os.Stat(p); os.IsNotExist(err) {
		os.MkdirAll(p, 0755)
		os.WriteFile(filepath.Join(p, "LEES MIJ.txt"), []byte(readme), 0644)
	}
}

func bootstrap() {
	bootstrapXtts()
	ensureFile("index.html", embIndex)
	ensureFile("remote.html", embRemote)
	ensureFile("verzoek.html", embVerzoek)
	ensureFile("tracks.json", []byte("[]"))
	ensureFile("admin.txt", []byte("# Wachtwoord voor het beheer (telefoonbediening).\r\n# Laat leeg = geen wachtwoord. Zet hieronder je wachtwoord op een eigen regel:\r\n"))
	ensureFile("blocklist.txt", []byte("# Geblokkeerde gast-ID's en IP-adressen (1 per regel). Beheerd via de bediening.\r\n"))
	ensureFile("spotify-api.txt", []byte("# Spotify-zoeken (optioneel): maak een gratis app op https://developer.spotify.com/dashboard\r\n# en zet hieronder je Client ID en Client Secret, gescheiden door een dubbele punt:\r\n# abc123...:def456...\r\n"))
	ensureFile("dj.txt", []byte("# Teksten voor de virtuele DJ. Regel begint met een categorie:\r\n#   intro:  = aankondiging van het nummer dat begint\r\n#   back:   = afkondiging vorige + door naar het nieuwe (echte-DJ-stijl)\r\n#   next:   = vooruitblik naar het volgende nummer\r\n#   filler: = losse feestkreet tussendoor\r\n#   shout:  = als een gast met naam een verzoek deed\r\n# Slimme categorieen: laat: middernacht: snel: rustig: mijlpaal: feest:\r\n#   (leeg = ingebouwde voorbeelden; zie Instellingen > Virtuele DJ)\r\n# Invoegvelden: {artiest} {titel} {volgende} {vorige} {naam} {feest} {tijd} {bpm} {aantal}\r\nintro: Daar is 'ie dan - {titel} van {artiest}!\r\nintro: Handen de lucht in, hier komt {titel}!\r\nintro: Zet 'm op scherp, dit is {artiest} met {titel}!\r\nintro: Deze gaat helemaal los: {titel}!\r\nintro: Volume omhoog, {titel}, nu!\r\nintro: Iedereen naar de dansvloer, {titel} van {artiest}!\r\nintro: Speciaal voor jullie: {titel}!\r\nintro: We knallen door met {titel}!\r\nintro: Voel je 'm al aankomen? {titel}, komt-ie!\r\nintro: Eentje om uit je dak te gaan: {titel} van {artiest}!\r\nback: Dat was {vorige}... en we gaan meteen door met {titel}!\r\nback: Je hoorde net {vorige}, en nu: {titel} van {artiest}!\r\nback: Wat een plaat, {vorige}! Maar wacht, hier is {titel}!\r\nback: Applaus voor {vorige}! En dan nu {titel}!\r\nback: {vorige} de boeken in, en daar komt {titel}!\r\nback: Geen tijd om uit te rusten na {vorige}, hier is {titel}!\r\nback: Vers van net: {vorige}. Door naar {titel} van {artiest}!\r\nnext: Straks komt {volgende}, dus blijf staan!\r\nnext: Na deze: {volgende}. Je wilt dit niet missen!\r\nnext: Hou je vast, zo dadelijk knalt {volgende} eruit!\r\nnext: Warmloop maar vast, straks is het {volgende}!\r\nfiller: Wat een sfeer hier, ik hoor jullie helemaal!\r\nfiller: Handjes in de lucht, allemaal!\r\nfiller: De dansvloer staat op ontploffen!\r\nfiller: Iedereen lekker bezig? Ik hoor 'ja'!\r\nfiller: Nog even doorzakken, de nacht is nog jong!\r\nfiller: Dit feest gaat de boeken in!\r\nfiller: Voetjes van de vloer, kom op!\r\nfiller: Even een slokje pakken en we gaan weer!\r\nshout: Groot verzoek van {naam}, deze komt eraan!\r\nshout: {naam} vroeg erom, dus hier is 'ie!\r\nshout: Speciaal voor {naam}, geniet ervan!\r\nshout: Deze is helemaal voor {naam}!\r\nshout: {naam} heeft 'm aangevraagd, handen op elkaar!\r\n"))
	ensureFile("teksten.txt", []byte("\xF0\x9F\x8E\x89 FEESTJE!!! \xF0\x9F\x8E\x89\r\n\xF0\x9F\x92\x83 Proficiat {naam}! \xF0\x9F\x95\xBA\r\n\xF0\x9F\xAA\xA9 Dansen alsof niemand kijkt! \xF0\x9F\xAA\xA9\r\n\xF0\x9F\x91\x91 {naam} is vandaag de baas! \xF0\x9F\x91\x91\r\n\xF0\x9F\x94\xA5 Deze DJ draait de pannen van het dak! \xF0\x9F\x94\xA5"))
	ensureDir("gifs", "Leg hier feest-GIF's neer (.gif/.webp/.png). Funny mode laat ze door het beeld zweven; GIF's met 'cat' in de naam doen mee als dansende kat.")
	ensureDir("muziek", "Leg hier je eigen mp3's (of m4a/ogg/flac). Naamgeving 'Artiest - Titel.mp3' wordt herkend. Toevoegen via de knop in de playlist.")
	ensureDir("videos", "Leg hier korte feest-filmpjes (mp4/webm). Tijdens mp3- en Spotify-nummers speelt er willekeurig eentje (zonder geluid) als achtergrond.")
	ensureDir("fotos", "Leg hier grappige foto's (jpg/png/webp). Zet 'Fotoshow' aan in de instellingen van de speler.")
	ensureDir("selfies", "Hier worden de selfies opgeslagen die gasten via de verzoekpagina insturen. Ze verschijnen automatisch in de fotoshow.")
	ensureDir("piper", "Zet hier Piper neer voor een natuurlijke, offline DJ-stem (gratis).\n\n1) Download piper voor Windows: https://github.com/rhasspy/piper/releases\n   (piper_windows_amd64.zip) en pak de inhoud UIT in deze map (piper.exe hier).\n2) Download een Nederlandse stem (.onnx en .onnx.json) van\n   https://huggingface.co/rhasspy/piper-voices/tree/main/nl en zet ze OOK hier.\n\nHerstart daarna de Jukebox. Zonder Piper blijft de DJ stil.\n\nTip: de Belgische stemmen nl_BE-nathalie-medium en nl_BE-rdh-medium klinken het best.\nMeerdere stemmen? Zet ze er allemaal in en vergelijk ze via Instellingen > DJ.")
	ensureDir("visuals", "Visual-plugins (zoals Winamp!): elk .js-bestand hier wordt geladen en doet mee in de visual-rotatie bij mp3/Spotify.\r\n\r\nEen plugin registreert zich zo:\r\n\r\nregisterVisual({\r\n  name: 'Mijn visual',\r\n  start: function(el, api){ /* teken in element el */ },\r\n  stop: function(){ /* opruimen */ }\r\n});\r\n\r\napi.analyser() geeft een Web Audio AnalyserNode (echte audio bij mp3, anders null).\r\napi.energy() geeft 0..1 beat-energie (werkt altijd).\r\napi.beat() geeft {bpm, phase (0..1 binnen de tel), count, pulse (1 op de tel), bass, mid, high, live, conf}.\r\napi.onBeat(function(b){...}) wordt op elke tel aangeroepen.\r\nZie voorbeeld-spectrum.js voor een compleet voorbeeld.")
	ensureFile("visuals/voorbeeld-spectrum.js", []byte(`registerVisual({
  name: 'Spectrum bars',
  start: function(el, api){
    var c = document.createElement('canvas');
    c.style.cssText = 'position:absolute;inset:0;width:100%;height:100%';
    el.appendChild(c);
    var ctx = c.getContext('2d');
    var self = this; this._run = true;
    function loop(){
      if(!self._run) return;
      requestAnimationFrame(loop);
      if(c.width !== el.clientWidth || c.height !== el.clientHeight){
        c.width = el.clientWidth; c.height = el.clientHeight;
      }
      var n = 48, vals = [], an = api.analyser();
      if(an){
        var arr = new Uint8Array(an.frequencyBinCount);
        an.getByteFrequencyData(arr);
        for(var i=0;i<n;i++) vals.push(arr[Math.floor(i*arr.length/(n*1.5))]/255);
      } else {
        var e = api.energy();
        for(var i=0;i<n;i++) vals.push(Math.max(0, e*(0.45+0.55*Math.sin(Date.now()/300+i*0.55))));
      }
      ctx.clearRect(0,0,c.width,c.height);
      var bw = c.width/n;
      for(var i=0;i<n;i++){
        var h = vals[i]*c.height*0.8;
        var hue = (i*300/n + Date.now()/40) % 360;
        ctx.fillStyle = 'hsl('+hue+',90%,55%)';
        ctx.fillRect(i*bw+2, c.height-h, bw-4, h);
        ctx.fillStyle = 'rgba(255,255,255,0.85)';
        ctx.fillRect(i*bw+2, c.height-h-4, bw-4, 3);
      }
    }
    loop();
  },
  stop: function(){ this._run = false; }
});
`))
}

var vidRe = regexp.MustCompile(`"videoId":"([a-zA-Z0-9_-]{11})"`)

func jsonOut(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
}

func client() *http.Client { return &http.Client{Timeout: 15 * time.Second} }

func handleResolve(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	var vid interface{} = nil
	if q != "" {
		u := "https://www.youtube.com/results?search_query=" + url.QueryEscape(q) + "&hl=en&gl=US"
		req, _ := http.NewRequest("GET", u, nil)
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")
		req.Header.Set("Cookie", "CONSENT=YES+1")
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
		if resp, err := client().Do(req); err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 3<<20))
			resp.Body.Close()
			if m := vidRe.FindSubmatch(body); m != nil {
				vid = string(m[1])
			}
		}
	}
	jsonOut(w, map[string]interface{}{"videoId": vid})
}

func handleOembed(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	out := map[string]interface{}{"title": nil, "author": nil}
	if id != "" {
		u := "https://www.youtube.com/oembed?url=https://www.youtube.com/watch?v=" + url.QueryEscape(id) + "&format=json"
		if resp, err := client().Get(u); err == nil {
			defer resp.Body.Close()
			var j map[string]interface{}
			if json.NewDecoder(resp.Body).Decode(&j) == nil {
				out["title"] = j["title"]
				out["author"] = j["author_name"]
			}
		}
	}
	jsonOut(w, out)
}

func handleSave(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "POST only", 405)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 10<<20))
	if err == nil {
		var chk interface{}
		if json.Unmarshal(body, &chk) == nil { // alleen geldige JSON opslaan
			saveMu.Lock()
			err = os.WriteFile(filepath.Join(root, "tracks.json"), body, 0644)
			saveMu.Unlock()
		} else {
			err = fmt.Errorf("ongeldige JSON")
		}
	}
	if err != nil {
		w.WriteHeader(500)
		jsonOut(w, map[string]interface{}{"ok": false, "error": err.Error()})
		return
	}
	jsonOut(w, map[string]interface{}{"ok": true})
}

func handleHueDiscover(w http.ResponseWriter, r *http.Request) {
	if resp, err := client().Get("https://discovery.meethue.com/"); err == nil {
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Write(b)
		return
	}
	jsonOut(w, []interface{}{})
}

func handleHue(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "POST only", 405)
		return
	}
	var j struct {
		IP     string      `json:"ip"`
		Method string      `json:"method"`
		Path   string      `json:"path"`
		Body   interface{} `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&j); err != nil || j.IP == "" || j.Path == "" {
		w.WriteHeader(400)
		jsonOut(w, map[string]interface{}{"error": "bad request"})
		return
	}
	// simpele beveiliging: alleen lokale netwerk-IP's toestaan
	if ip := net.ParseIP(j.IP); ip == nil || !(ip.IsPrivate() || ip.IsLoopback()) {
		w.WriteHeader(400)
		jsonOut(w, map[string]interface{}{"error": "alleen lokale IP-adressen"})
		return
	}
	var rd io.Reader
	if j.Body != nil {
		b, _ := json.Marshal(j.Body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(strings.ToUpper(j.Method), "http://"+j.IP+j.Path, rd)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		w.WriteHeader(500)
		jsonOut(w, map[string]interface{}{"error": err.Error()})
		return
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Write(b)
}

func openBrowser(u string) {
	pf := os.Getenv("ProgramFiles")
	pf86 := os.Getenv("ProgramFiles(x86)")
	lad := os.Getenv("LOCALAPPDATA")
	for _, c := range []string{
		filepath.Join(pf, `Google\Chrome\Application\chrome.exe`),
		filepath.Join(pf86, `Google\Chrome\Application\chrome.exe`),
		filepath.Join(lad, `Google\Chrome\Application\chrome.exe`),
	} {
		if _, err := os.Stat(c); err == nil {
			exec.Command(c, u).Start()
			return
		}
	}
	exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
}

func main() {
	exe, _ := os.Executable()
	root = filepath.Dir(exe)
	bootstrap()
	loadBlocked()
	autostartXtts()
	go func() {
		if n, b := pruneVoiceCache(); n > 0 {
			fmt.Printf("  Stem-cache opgeruimd: %d oude opnames (%.0f MB)\n", n, float64(b)/(1<<20))
		}
	}()
	// XTTS-server mee afsluiten als de jukebox stopt (Ctrl+C of venster sluiten).
	go func() {
		c := make(chan os.Signal, 1)
		signal.Notify(c, os.Interrupt, syscall.SIGTERM)
		<-c
		stopXtts()
		os.Exit(0)
	}()

	mux := http.NewServeMux()

	var muClients sync.Mutex
	clients := map[chan string]bool{} // waarde: true = "lite" (telefoons: geen beat-stroom)
	lastState := ""
	broadcast := func(msg string) {
		aud := strings.HasPrefix(msg, `{"type":"aud"`) || strings.HasPrefix(msg, `{"type":"pos"`)
		muClients.Lock()
		for c, lite := range clients {
			if lite && aud {
				continue // beat-stroom (~30/s) en afspeelpositie: telefoons doen er niets mee
			}
			select {
			case c <- msg:
			default:
			}
		}
		muClients.Unlock()
	}
	broadcastFn = broadcast
	// Native audio-processor: vang systeemgeluid op (Windows loopback) en zend energie.
	// ~30x per seconde: banden + BPM + tijdstip van de laatste beat (servertijd), zodat
	// alle schermen zelf vloeiend de beat-fase kunnen uitrekenen.
	startLoopbackEnergy(func(st BeatState) {
		broadcast(fmt.Sprintf(`{"type":"aud","srv":true,"e":%.3f,"b":%.3f,"m":%.3f,"h":%.3f,"bpm":%.2f,"c":%.2f,"bt":%.1f,"bp":%.2f}`,
			st.E, st.Bass, st.Mid, st.High, st.BPM, st.Conf, st.Last, st.Period))
	})
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		fl, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "no stream", 500)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		ch := make(chan string, 32)
		muClients.Lock()
		clients[ch] = r.URL.Query().Get("lite") == "1"
		muClients.Unlock()
		defer func() { muClients.Lock(); delete(clients, ch); muClients.Unlock() }()
		fmt.Fprintf(w, "data: {\"type\":\"hello\"}\n\n")
		muClients.Lock()
		ls := lastState
		muClients.Unlock()
		if ls != "" {
			fmt.Fprintf(w, "data: %s\n\n", ls)
		}
		fl.Flush()
		for {
			select {
			case msg := <-ch:
				fmt.Fprintf(w, "data: %s\n\n", msg)
				fl.Flush()
			case <-r.Context().Done():
				return
			}
		}
	})
	mux.HandleFunc("/cmd", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "POST only", 405)
			return
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		var msg map[string]interface{}
		if json.Unmarshal(body, &msg) != nil {
			http.Error(w, "bad json", 400)
			return
		}
		mtype, _ := msg["type"].(string)
		maction, _ := msg["action"].(string)
		guestSafe := map[string]bool{"reaction": true, "downvote": true, "gmsg": true, "getcfg": true, "request": true}
		// gasten mogen ook 'cmd' met action 'getcfg' (instellingen opvragen)
		guestCmd := mtype == "cmd" && maction == "getcfg"
		if guestSafe[mtype] || guestCmd {
			cid, _ := msg["cid"].(string)
			if isBlockedKey(cid, clientIP(r)) {
				jsonOut(w, map[string]interface{}{"ok": false, "blocked": true})
				return
			}
		} else if !isAdmin(r) {
			http.Error(w, "auth required", 403)
			return
		}
		trimmed := strings.TrimSpace(string(body))
		if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
			trimmed = trimmed[:len(trimmed)-1] + fmt.Sprintf(",\"st\":%d}", time.Now().UnixMilli())
			body = []byte(trimmed)
		}
		if mtype == "pos" {
			partyMu.Lock()
			partyLastPos, partyLastAt = string(body), time.Now()
			partyMu.Unlock()
		}
		if strings.Contains(string(body), "\"type\":\"state\"") {
			muClients.Lock()
			lastState = string(body)
			muClients.Unlock()
		}
		broadcast(string(body))
		jsonOut(w, map[string]interface{}{"ok": true})
	})
	serverPort := new(int)
	mux.HandleFunc("/ytsearch", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, ytSearch(r.URL.Query().Get("q"), 6))
	})
	var spTokMu sync.Mutex
	spTok := ""
	var spTokExp time.Time
	spCreds := func() (string, string) {
		b, err := os.ReadFile(filepath.Join(root, "spotify-api.txt"))
		if err != nil {
			return "", ""
		}
		for _, l := range strings.Split(string(b), "\n") {
			l = strings.TrimSpace(l)
			if l == "" || strings.HasPrefix(l, "#") {
				continue
			}
			parts := strings.SplitN(l, ":", 2)
			if len(parts) == 2 && len(parts[0]) > 10 && len(parts[1]) > 10 {
				return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
			}
		}
		return "", ""
	}
	mux.HandleFunc("/spsearch", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		id, secret := spCreds()
		if id == "" {
			jsonOut(w, map[string]interface{}{"nokey": true})
			return
		}
		spTokMu.Lock()
		if spTok == "" || time.Now().After(spTokExp) {
			req, _ := http.NewRequest("POST", "https://accounts.spotify.com/api/token",
				strings.NewReader("grant_type=client_credentials"))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(id+":"+secret)))
			if resp, err := client().Do(req); err == nil {
				var j struct {
					Token string `json:"access_token"`
					Exp   int    `json:"expires_in"`
				}
				json.NewDecoder(resp.Body).Decode(&j)
				resp.Body.Close()
				spTok = j.Token
				spTokExp = time.Now().Add(time.Duration(j.Exp-60) * time.Second)
			}
		}
		tok := spTok
		spTokMu.Unlock()
		out := []map[string]string{}
		if tok != "" && q != "" {
			req, _ := http.NewRequest("GET", "https://api.spotify.com/v1/search?type=track&limit=6&q="+url.QueryEscape(q), nil)
			req.Header.Set("Authorization", "Bearer "+tok)
			if resp, err := client().Do(req); err == nil {
				var j struct {
					Tracks struct {
						Items []struct {
							ID      string `json:"id"`
							Name    string `json:"name"`
							Artists []struct {
								Name string `json:"name"`
							} `json:"artists"`
						} `json:"items"`
					} `json:"tracks"`
				}
				json.NewDecoder(resp.Body).Decode(&j)
				resp.Body.Close()
				for _, it := range j.Tracks.Items {
					artist := ""
					if len(it.Artists) > 0 {
						artist = it.Artists[0].Name
					}
					out = append(out, map[string]string{"id": it.ID, "artist": artist, "title": it.Name})
				}
			}
		}
		jsonOut(w, out)
	})
	broadcastBoard := func() {
		reqMu.Lock()
		b, _ := json.Marshal(reqBoard)
		reqMu.Unlock()
		broadcast(`{"type":"reqboard","board":` + string(b) + `}`)
	}
	mux.HandleFunc("/needauth", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]interface{}{"protected": adminPass() != ""})
	})
	mux.HandleFunc("/adminauth", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Pw string }
		json.NewDecoder(r.Body).Decode(&in)
		pw := adminPass()
		jsonOut(w, map[string]interface{}{"ok": pw == "" || in.Pw == pw})
	})
	mux.HandleFunc("/block", func(w http.ResponseWriter, r *http.Request) {
		if !isAdmin(r) {
			http.Error(w, "auth", 403)
			return
		}
		var in struct{ Cid, IP string }
		json.NewDecoder(r.Body).Decode(&in)
		addBlock(in.Cid, in.IP)
		jsonOut(w, map[string]interface{}{"ok": true})
	})
	mux.HandleFunc("/reqboard", func(w http.ResponseWriter, r *http.Request) {
		reqMu.Lock()
		defer reqMu.Unlock()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(reqBoard)
	})
	mux.HandleFunc("/reqsubmit", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Track json.RawMessage `json:"track"`
			Name  string          `json:"name"`
			Cid   string          `json:"cid"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.Track) == 0 {
			http.Error(w, "bad", 400)
			return
		}
		if isBlockedKey(in.Cid, clientIP(r)) {
			jsonOut(w, map[string]interface{}{"ok": false, "blocked": true})
			return
		}
		id := fmt.Sprintf("%d", time.Now().UnixNano())
		reqMu.Lock()
		reqBoard = append(reqBoard, &reqItem{ID: id, Track: in.Track, Name: in.Name, Votes: 1, Cid: in.Cid, IP: clientIP(r), voters: map[string]bool{in.Cid: true}})
		reqMu.Unlock()
		broadcastBoard()
		jsonOut(w, map[string]interface{}{"ok": true, "id": id})
	})
	mux.HandleFunc("/reqvote", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ ID, Cid string }
		json.NewDecoder(r.Body).Decode(&in)
		if isBlockedKey(in.Cid, clientIP(r)) {
			jsonOut(w, map[string]interface{}{"ok": false, "blocked": true})
			return
		}
		reqMu.Lock()
		for _, it := range reqBoard {
			if it.ID == in.ID {
				if it.voters == nil {
					it.voters = map[string]bool{}
				}
				if !it.voters[in.Cid] {
					it.voters[in.Cid] = true
					it.Votes++
				}
				break
			}
		}
		reqMu.Unlock()
		broadcastBoard()
		jsonOut(w, map[string]interface{}{"ok": true})
	})
	mux.HandleFunc("/reqremove", func(w http.ResponseWriter, r *http.Request) {
		if !isAdmin(r) {
			http.Error(w, "auth", 403)
			return
		}
		var in struct{ ID string }
		json.NewDecoder(r.Body).Decode(&in)
		reqMu.Lock()
		out := reqBoard[:0]
		for _, it := range reqBoard {
			if it.ID != in.ID {
				out = append(out, it)
			}
		}
		reqBoard = out
		reqMu.Unlock()
		broadcastBoard()
		jsonOut(w, map[string]interface{}{"ok": true})
	})
	mux.HandleFunc("/photo", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "POST", 405)
			return
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 8<<20))
		var in struct {
			Data string
			Cid  string
		}
		if json.Unmarshal(body, &in) != nil {
			http.Error(w, "bad", 400)
			return
		}
		if isBlockedKey(in.Cid, clientIP(r)) {
			jsonOut(w, map[string]interface{}{"ok": false, "blocked": true})
			return
		}
		d := in.Data
		if i := strings.Index(d, ","); strings.HasPrefix(d, "data:") && i > 0 {
			d = d[i+1:]
		}
		raw, err := base64.StdEncoding.DecodeString(d)
		if err != nil || len(raw) < 100 {
			http.Error(w, "bad image", 400)
			return
		}
		os.MkdirAll(filepath.Join(root, "selfies"), 0755)
		name := fmt.Sprintf("selfie-%d.jpg", time.Now().UnixNano())
		os.WriteFile(filepath.Join(root, "selfies", name), raw, 0644)
		broadcast(`{"type":"newphoto","file":"selfies/` + name + `"}`)
		jsonOut(w, map[string]interface{}{"ok": true})
	})
	mux.HandleFunc("/now", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]interface{}{"t": time.Now().UnixMilli()})
	})
	// Instellingen in settings.json naast de exe (i.p.v. alleen in de browser),
	// zodat ze een browser-reset overleven en mee kunnen op een USB-stick.
	mux.HandleFunc("/settings", func(w http.ResponseWriter, r *http.Request) {
		p := filepath.Join(root, "settings.json")
		if r.Method == http.MethodPost {
			if !isAdmin(r) {
				http.Error(w, "forbidden", 403)
				return
			}
			b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			var probe map[string]interface{}
			if json.Unmarshal(b, &probe) != nil {
				http.Error(w, "bad json", 400)
				return
			}
			pretty, _ := json.MarshalIndent(probe, "", "  ")
			saveMu.Lock()
			err := os.WriteFile(p+".tmp", pretty, 0644)
			if err == nil {
				err = os.Rename(p+".tmp", p)
			}
			saveMu.Unlock()
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			jsonOut(w, map[string]interface{}{"ok": true})
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if b, err := os.ReadFile(p); err == nil && len(bytes.TrimSpace(b)) > 0 {
			w.Write(b)
			return
		}
		w.Write([]byte("{}"))
	})
	// Analyse per mp3 (luidheid + beat-raster) in analyse.json naast de exe.
	var anaMu sync.Mutex
	mux.HandleFunc("/analysis", func(w http.ResponseWriter, r *http.Request) {
		p := filepath.Join(root, "analyse.json")
		anaMu.Lock()
		defer anaMu.Unlock()
		all := map[string]json.RawMessage{}
		if b, err := os.ReadFile(p); err == nil {
			json.Unmarshal(b, &all)
		}
		if r.Method == http.MethodPost {
			var req struct {
				Src  string          `json:"src"`
				Data json.RawMessage `json:"data"`
			}
			b, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
			if json.Unmarshal(b, &req) != nil || req.Src == "" || len(req.Data) == 0 {
				http.Error(w, "bad", 400)
				return
			}
			all[req.Src] = req.Data
			out, _ := json.Marshal(all)
			if os.WriteFile(p+".tmp", out, 0644) == nil {
				os.Rename(p+".tmp", p)
			}
			jsonOut(w, map[string]interface{}{"ok": true})
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		jsonOut(w, all)
	})
	// Systeem-audio-processor aan/uit (opt-in vanuit de client). Standaard uit.
	mux.HandleFunc("/audioproc", func(w http.ResponseWriter, r *http.Request) {
		SetAudioProc(r.URL.Query().Get("on") == "1")
		w.Write([]byte("ok"))
	})
	// Piper DJ-stem (lokale offline TTS)
	mux.HandleFunc("/dj-voice-status", handleVoiceStatus)
	mux.HandleFunc("/say", handleSay)
	mux.HandleFunc("/say2", handleSay2)
	mux.HandleFunc("/dj-cache-clear", handleVoiceCacheClear)
	mux.HandleFunc("/xtts-status", handleXttsStatus)
	mux.HandleFunc("/healthcheck", handleHealthcheck)
	mux.HandleFunc("/aidj/state", handleAiState)
	mux.HandleFunc("/aidj/run", handleAiRun)
	mux.HandleFunc("/aidj/status", handleAiStatus)
	mux.HandleFunc("/aidj/names", handleAiNames)
	mux.HandleFunc("/lyrics", handleLyrics)
	registerQuiz(mux)
	registerLogboek(mux)
	registerLyricSync(mux)
	mux.HandleFunc("/mcp", handleMCP)
	mux.HandleFunc("/funnylist", func(w http.ResponseWriter, r *http.Request) {
		out := []string{}
		if b, err := os.ReadFile(filepath.Join(root, "teksten.txt")); err == nil {
			for _, l := range strings.Split(string(b), "\n") {
				l = strings.TrimSpace(strings.TrimSuffix(l, "\r"))
				if l != "" {
					out = append(out, l)
				}
			}
		}
		jsonOut(w, out)
	})
	mux.HandleFunc("/djlist", func(w http.ResponseWriter, r *http.Request) {
		out := []string{}
		if b, err := os.ReadFile(filepath.Join(root, "dj.txt")); err == nil {
			for _, l := range strings.Split(string(b), "\n") {
				l = strings.TrimSpace(strings.TrimSuffix(l, "\r"))
				if l != "" && !strings.HasPrefix(l, "#") {
					out = append(out, l)
				}
			}
		}
		jsonOut(w, out)
	})
	mux.HandleFunc("/djsave", func(w http.ResponseWriter, r *http.Request) {
		if !isAdmin(r) {
			http.Error(w, "auth", 403)
			return
		}
		if r.Method != "POST" {
			http.Error(w, "POST only", 405)
			return
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		var lines []string
		if json.Unmarshal(body, &lines) != nil {
			http.Error(w, "bad json", 400)
			return
		}
		saveMu.Lock()
		err := os.WriteFile(filepath.Join(root, "dj.txt"), []byte(strings.Join(lines, "\r\n")+"\r\n"), 0644)
		saveMu.Unlock()
		jsonOut(w, map[string]interface{}{"ok": err == nil})
	})
	mux.HandleFunc("/funnysave", func(w http.ResponseWriter, r *http.Request) {
		if !isAdmin(r) {
			http.Error(w, "auth", 403)
			return
		}
		if r.Method != "POST" {
			http.Error(w, "POST only", 405)
			return
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		var lines []string
		if json.Unmarshal(body, &lines) != nil {
			http.Error(w, "bad json", 400)
			return
		}
		saveMu.Lock()
		err := os.WriteFile(filepath.Join(root, "teksten.txt"), []byte(strings.Join(lines, "\r\n")+"\r\n"), 0644)
		saveMu.Unlock()
		jsonOut(w, map[string]interface{}{"ok": err == nil})
	})
	mux.HandleFunc("/display", func(w http.ResponseWriter, r *http.Request) {
		b, err := os.ReadFile(filepath.Join(root, "index.html"))
		if err != nil {
			http.Error(w, "index.html ontbreekt", 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(b)
	})
	mux.HandleFunc("/myip", func(w http.ResponseWriter, r *http.Request) {
		ips := []string{}
		if addrs, err := net.InterfaceAddrs(); err == nil {
			for _, a := range addrs {
				if ipn, ok := a.(*net.IPNet); ok && !ipn.IP.IsLoopback() && ipn.IP.To4() != nil {
					ips = append(ips, ipn.IP.String())
				}
			}
		}
		jsonOut(w, map[string]interface{}{"ips": ips, "port": *serverPort})
	})
	mux.HandleFunc("/resolve", handleResolve)
	mux.HandleFunc("/oembed", handleOembed)
	mux.HandleFunc("/save", func(w http.ResponseWriter, r *http.Request) {
		if !isAdmin(r) {
			http.Error(w, "auth", 403)
			return
		}
		handleSave(w, r)
	})
	mux.HandleFunc("/huediscover", handleHueDiscover)
	mux.HandleFunc("/hue", func(w http.ResponseWriter, r *http.Request) {
		if !isAdmin(r) {
			http.Error(w, "auth", 403)
			return
		}
		handleHue(w, r)
	})
	dirList := func(sub string, exts []string) []string {
		out := []string{}
		entries, err := os.ReadDir(filepath.Join(root, sub))
		if err == nil {
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				n := strings.ToLower(e.Name())
				for _, x := range exts {
					if strings.HasSuffix(n, x) {
						out = append(out, sub+"/"+e.Name())
						break
					}
				}
			}
		}
		return out
	}
	mux.HandleFunc("/giflist", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, dirList("gifs", []string{".gif", ".webp", ".png", ".apng"}))
	})
	mux.HandleFunc("/mp3list", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, dirList("muziek", []string{".mp3", ".m4a", ".ogg", ".wav", ".flac"}))
	})
	mux.HandleFunc("/vidlist", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, dirList("videos", []string{".mp4", ".webm", ".mov", ".m4v"}))
	})
	mux.HandleFunc("/vizlist", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, dirList("visuals", []string{".js"}))
	})
	mux.HandleFunc("/fotolist", func(w http.ResponseWriter, r *http.Request) {
		exts := []string{".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp"}
		out := dirList("fotos", exts)
		out = append(out, dirList("selfies", exts)...)
		jsonOut(w, out)
	})
	mux.HandleFunc("/spoembed", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		out := map[string]interface{}{"title": nil}
		if id != "" {
			u := "https://open.spotify.com/oembed?url=" + url.QueryEscape("https://open.spotify.com/track/"+id)
			if resp, err := client().Get(u); err == nil {
				defer resp.Body.Close()
				var j map[string]interface{}
				if json.NewDecoder(resp.Body).Decode(&j) == nil {
					out["title"] = j["title"]
				}
			}
		}
		jsonOut(w, out)
	})
	fs := http.FileServer(http.Dir(root))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		fs.ServeHTTP(w, r)
	}))

	var ln net.Listener
	var err error
	port := 0
	for p := 8765; p <= 8790; p++ {
		ln, err = net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", p))
		if err == nil {
			port = p
			break
		}
	}
	if port == 0 {
		fmt.Println("Kon geen vrije poort vinden.")
		fmt.Scanln()
		return
	}
	*serverPort = port
	serverPortVal = port
	u := fmt.Sprintf("http://localhost:%d/", port)
	fmt.Println()
	fmt.Println("  Jukebox draait op " + u)
	fmt.Println("  Laat dit venster open tijdens het feest (sluiten = stoppen).")
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && !ipn.IP.IsLoopback() && ipn.IP.To4() != nil {
				fmt.Printf("  Bediening (telefoon/tablet): http://%s:%d/remote.html\n", ipn.IP.String(), port)
				fmt.Printf("  Verzoeknummers (gasten):     http://%s:%d/verzoek.html\n", ipn.IP.String(), port)
				fmt.Printf("  Beeld-only (tv/app):         http://%s:%d/display\n", ipn.IP.String(), port)
			}
		}
	}
	fmt.Println()
	if os.Getenv("JUKEBOX_NOBROWSER") == "" { // bv. voor tests of een server zonder scherm
		go openBrowser(u)
	}
	http.Serve(ln, mux)
}

var ytRe = regexp.MustCompile(`(?s)"videoId":"([a-zA-Z0-9_-]{11})".{0,600}?"title":\{"runs":\[\{"text":"((?:[^"\\]|\\.)*)"`)

// ytSearch zoekt op YouTube (zonder API-sleutel) en geeft videoId + titel terug.
func ytSearch(q string, max int) []map[string]string {
	out := []map[string]string{}
	if q == "" {
		return out
	}
	u := "https://www.youtube.com/results?search_query=" + url.QueryEscape(q) + "&hl=nl"
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("Accept-Language", "nl,en;q=0.9")
	req.Header.Set("Cookie", "CONSENT=YES+1")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
	resp, err := client().Do(req)
	if err != nil {
		return out
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 3<<20))
	resp.Body.Close()
	seen := map[string]bool{}
	for _, m := range ytRe.FindAllSubmatch(body, 2*max+4) {
		id := string(m[1])
		if seen[id] {
			continue
		}
		seen[id] = true
		title := string(m[2])
		if t2, err := strconv.Unquote(`"` + title + `"`); err == nil {
			title = t2
		}
		out = append(out, map[string]string{"videoId": id, "title": title})
		if len(out) >= max {
			break
		}
	}
	return out
}
