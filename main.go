package main

import (
	"encoding/base64"
	_ "embed"
	"sync"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var root string
var saveMu sync.Mutex

//go:embed assets/index.html
var embIndex []byte

//go:embed assets/remote.html
var embRemote []byte

//go:embed assets/verzoek.html
var embVerzoek []byte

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
	ensureFile("index.html", embIndex)
	ensureFile("remote.html", embRemote)
	ensureFile("verzoek.html", embVerzoek)
	ensureFile("tracks.json", []byte("[]"))
	ensureFile("spotify-api.txt", []byte("# Spotify-zoeken (optioneel): maak een gratis app op https://developer.spotify.com/dashboard\r\n# en zet hieronder je Client ID en Client Secret, gescheiden door een dubbele punt:\r\n# abc123...:def456...\r\n"))
	ensureFile("teksten.txt", []byte("\xF0\x9F\x8E\x89 FEESTJE!!! \xF0\x9F\x8E\x89\r\n\xF0\x9F\x92\x83 Proficiat {naam}! \xF0\x9F\x95\xBA\r\n\xF0\x9F\xAA\xA9 Dansen alsof niemand kijkt! \xF0\x9F\xAA\xA9\r\n\xF0\x9F\x91\x91 {naam} is vandaag de baas! \xF0\x9F\x91\x91\r\n\xF0\x9F\x94\xA5 Deze DJ draait de pannen van het dak! \xF0\x9F\x94\xA5"))
	ensureDir("gifs", "Leg hier feest-GIF's neer (.gif/.webp/.png). Funny mode laat ze door het beeld zweven; GIF's met 'cat' in de naam doen mee als dansende kat.")
	ensureDir("muziek", "Leg hier je eigen mp3's (of m4a/ogg/flac). Naamgeving 'Artiest - Titel.mp3' wordt herkend. Toevoegen via de knop in de playlist.")
	ensureDir("videos", "Leg hier korte feest-filmpjes (mp4/webm). Tijdens mp3- en Spotify-nummers speelt er willekeurig eentje (zonder geluid) als achtergrond.")
	ensureDir("fotos", "Leg hier grappige foto's (jpg/png/webp). Zet 'Fotoshow' aan in de instellingen van de speler.")
	ensureDir("visuals", "Visual-plugins (zoals Winamp!): elk .js-bestand hier wordt geladen en doet mee in de visual-rotatie bij mp3/Spotify.\r\n\r\nEen plugin registreert zich zo:\r\n\r\nregisterVisual({\r\n  name: 'Mijn visual',\r\n  start: function(el, api){ /* teken in element el */ },\r\n  stop: function(){ /* opruimen */ }\r\n});\r\n\r\napi.analyser() geeft een Web Audio AnalyserNode (echte audio bij mp3, anders null).\r\napi.energy() geeft 0..1 beat-energie (werkt altijd).\r\nZie voorbeeld-spectrum.js voor een compleet voorbeeld.")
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

	mux := http.NewServeMux()

	var muClients sync.Mutex
	clients := map[chan string]bool{}
	lastState := ""
	broadcast := func(msg string) {
		muClients.Lock()
		for c := range clients {
			select {
			case c <- msg:
			default:
			}
		}
		muClients.Unlock()
	}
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
		clients[ch] = true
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
		var chk interface{}
		if json.Unmarshal(body, &chk) != nil {
			http.Error(w, "bad json", 400)
			return
		}
		trimmed := strings.TrimSpace(string(body))
		if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
			trimmed = trimmed[:len(trimmed)-1] + fmt.Sprintf(",\"st\":%d}", time.Now().UnixMilli())
			body = []byte(trimmed)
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
	ytRe := regexp.MustCompile(`(?s)"videoId":"([a-zA-Z0-9_-]{11})".{0,600}?"title":\{"runs":\[\{"text":"((?:[^"\\]|\\.)*)"`)
	mux.HandleFunc("/ytsearch", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		out := []map[string]string{}
		if q != "" {
			u := "https://www.youtube.com/results?search_query=" + url.QueryEscape(q) + "&hl=nl"
			req, _ := http.NewRequest("GET", u, nil)
			req.Header.Set("Accept-Language", "nl,en;q=0.9")
			req.Header.Set("Cookie", "CONSENT=YES+1")
			req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
			if resp, err := client().Do(req); err == nil {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 3<<20))
				resp.Body.Close()
				seen := map[string]bool{}
				for _, m := range ytRe.FindAllSubmatch(body, 12) {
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
					if len(out) >= 6 {
						break
					}
				}
			}
		}
		jsonOut(w, out)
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
	mux.HandleFunc("/now", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]interface{}{"t": time.Now().UnixMilli()})
	})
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
	mux.HandleFunc("/funnysave", func(w http.ResponseWriter, r *http.Request) {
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
	mux.HandleFunc("/save", handleSave)
	mux.HandleFunc("/huediscover", handleHueDiscover)
	mux.HandleFunc("/hue", handleHue)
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
		jsonOut(w, dirList("fotos", []string{".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp"}))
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
	go openBrowser(u)
	http.Serve(ln, mux)
}
