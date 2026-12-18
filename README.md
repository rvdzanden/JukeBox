# 🎉 JukeBox — Party Video Jukebox

Een stand-alone party-jukebox voor Windows die YouTube-videoclips, eigen mp3's en Spotify-nummers volautomatisch achter elkaar afspeelt — met visuals, een dansende kat, Philips Hue-lichtshow, bediening via je telefoon en een verzoeknummerpagina voor gasten.

Gebouwd voor feestjes: zet de speler op een beamer of tv, bedien alles vanaf de bank, en laat je gasten zelf platen aanvragen.

**⬇️ Download: [Jukebox.exe (nieuwste release)](https://github.com/rvdzanden/JukeBox/releases/latest)** — geen installatie nodig.

## ✨ Functies

| Functie | Omschrijving |
|---|---|
| 🎬 YouTube-jukebox | Speelt per nummer automatisch de best passende YouTube-clip en schakelt zelf door |
| 🎵 Eigen mp3's | Speelt lokale muziekbestanden af met feest-visuals in beeld |
| 🟢 Spotify | Speelt Spotify-tracks via de officiële embed-speler |
| 📜 Playlist-beheer | Toevoegen (link of "Artiest - Titel"), verwijderen, herordenen, shuffle, m3u8 import/export |
| 🔍 Dubbel zoeken | Zoekt tegelijk op YouTube en Spotify en laat je kiezen welke versie je toevoegt |
| 🖥️ Front-end / back-end | Speler op de beamer, live bediening op telefoon of tablet |
| 🎤 Verzoeknummers | Gasten zoeken op YouTube/Spotify en sturen een bestaand nummer in; jij keurt goed of zet auto-modus aan |
| 💬 Gastberichten | Gasten sturen een berichtje dat groot op het scherm verschijnt |
| 🔳 QR-code in beeld | Scanbare QR op de speler die direct naar de gastenpagina linkt |
| 🐱 Dansende kat | Visualizer die op de beat danst (echte audio-analyse bij mp3's) |
| 😜 Funny mode | Zwevende emoji's/GIF's en wisselende feestteksten door het beeld |
| 📸 Fotoshow | Toont eigen foto's tijdens mp3/Spotify-nummers |
| 🌈 Milkdrop (Winamp) | De legendarische Winamp-visualizer (Butterchurn) met honderden presets |
| 🧩 Visual-plugins | Eigen visuals in de map `visuals/` — meegeleverd: Dancing Bot, Stick Figures, Oscilloscoop, Vuurwerk, Sterrenveld, Spectrum bars |
| 💡 Philips Hue | Lampen kleuren mee per nummer, met flits bij nummerwissel |
| 🖥️ DJ-controlecentrum | De pc-pagina is een admin-dashboard: mini-preview van de beamer, nu/straks, verzoekwachtrij, bediening — geen zware visuals |
| 📺 Beeld-modus | Tweede scherm (tv/tablet) toont de visuals gedempt en volgt de pc live |
| 🎉 Confetti | Knal confetti over beamer en tv, vanaf pc of telefoon |
| ❤️ Live reacties | Gasten sturen emoji's die groot over het scherm zweven |
| 🗳️ Stem-verzoeken | Gasten kiezen uit echte zoekresultaten, stemmen op elkaars verzoeken; jij keurt goed of auto |
| 👎 Skip-stemming | Genoeg unieke tegenstemmen schakelt door |
| 📣 Naam-shoutout | "Speciaal verzoek van …" groot in beeld bij een goedgekeurd verzoek |
| 🤳 Selfie-inzendingen | Gasten sturen een selfie (opgeslagen in selfies/), verschijnt als pop-up en in de fotoshow |
| 🎧 Auto-DJ | Lege lijst? Jukebox zoekt zelf verwante nummers bij |
| 🎙️ Virtuele DJ | Spraak-DJ (Piper, offline) die nummers aankondigt, afkondigt en leuke dingen roept; praatgraagheid instelbaar (bewerkbaar dj.txt) |
| 🤖 Claude als DJ | Claude (via je eigen Claude Code-inlog en -abonnement) bekijkt tijdens het feest de wachtrij, ordent of voegt nummers toe en schrijft per nummer een eigen aankondiging; alleen toegang tot de jukebox, verzoeknummers van gasten blijven beschermd |
| 🎤 Meezingteksten | Songtekst onderin beeld, gelijk met de muziek (karaoke), via LRCLIB; alleen als de lengte klopt, bewaard in `teksten-cache` |
| 🎧 Tekst automatisch gelijk | Whisper (spraakherkenning, lokaal op de videokaart, in de XTTS-omgeving) luistert ±30 s mee via het systeemgeluid en zet de meezingtekst per nummer gelijk met de zang; onthouden in namen.json. Installeren: `xtts\installeer-whisper.bat` |
| 📻 Jingles | Af en toe een radiojingle in de DJ-stem (ook je eigen XTTS-stem) met radio-effect en geluidseffect; teksten onder `jingle:` in dj.txt |
| 🌙 Opbouw van de avond | Claude volgt opwarmen → piek → afbouw → vaste afsluiter op de eindtijd, en weegt reacties en skip-stemmen per nummer mee |
| 🧠 XTTS-v2 (GPU) | Optionele, veel natuurlijkere DJ-stem op je NVIDIA-videokaart; één stem voor Nederlands én Engels, eigen stem klonen kan; valt automatisch terug op Piper |
| 🗓️ Slimme DJ-teksten | Geen herhaling, en regels voor laat op de avond, middernacht, tempo (BPM), mijlpalen en de feestnaam, met velden {tijd} {bpm} {aantal} |
| 🗣️ Natuurlijke stem | Instelbare intonatie, pauzes en tempo, radio-klank en galm; Engelse titels in een Engelse stem; YouTube-titels worden opgeschoond (geen “Official Video”/“VEVO”) |
| 🔉 Slim dempen | De muziek dempt of vloeit onder de stem tijdens aankondigingen (instelbaar: volledig / radiostijl / zacht) |
| 🔊 Systeem-audio (app) | De .exe luistert zélf naar het Windows-systeemgeluid (WASAPI-loopback) en laat álle visuals op de échte muziek meelopen — ook YouTube en Spotify — **zonder** tab/scherm te delen en zonder toestemmingsvenster |
| 🥁 Beat-synchronisatie | Echte beat-tracker in de app (kick/snare-detectie, tempo + fase, voorspelt de volgende tel) voor YouTube/Spotify via systeem-audio; mp3's krijgen vooraf een exact beat-raster. Kat, scrolltekst, Milkdrop, plugins en Hue bewegen op dezelfde tel, ook op de beamer; instelbare correctie voor beamer- en lampvertraging |
| 📽️ Beamer-sync | De beamer volgt de muziek op ±20 ms: precieze afspeelpositie (ook bij YouTube), servertijd, korte snelheidscorrecties en zelf-lerende sprongen; instelbare beamervertraging met synctest (pc tikt, beamer flitst) |
| 🎯 Muziekquiz | Meerkeuzevragen op de beamer (onder/links/rechts), gasten spelen mee op de verzoekpagina; wie zingt dit / hoe heet dit (namen even verborgen), uit welk jaar, en vragen van Claude uit Wikipedia; punten voor goed + snelheid, stand op de beamer |
| 🎛️ BPM-meter | Op het admin-dashboard: live niveaubalk, beat-flits, gedetecteerde BPM én de actieve audio-bron — zo zie je meteen of het geluid echt binnenkomt |
| ⏱️ Voortgang | Voortgangsbalk met verstreken/resterende tijd en totale duur op het dashboard |
| 🎚️ Volume gelijktrekken | Eigen mp3's worden gemeten (LUFS, omroepnorm) en even hard gezet als YouTube |
| ✅ Feestcheck | Eén knop die internet, stemmen, bestanden, Hue, netwerk en de playlist controleert |
| 💾 settings.json | Alle instellingen staan in settings.json naast de exe (overleeft een browser-reset, mee op USB) |
| 🔒 Beheer-wachtwoord | Telefoonbediening met wachtwoord (admin.txt); pc = altijd toegang |
| 🚫 Gasten blokkeren | Lastposten blokkeren op gast-ID/IP (blocklist.txt) |
| ⚙️ Alles instelbaar | Volledig-scherm instellingen met tabbladen (Algemeen, In beeld, Visuals, Afspelen, DJ, Gasten, Licht) en een zoekveld |

## 🚀 Snel starten

1. Download `Jukebox.exe` en zet hem in een (lege) map.
2. Dubbelklik. Bij de eerste start maakt het programma zelf aan:
   - `tracks.json` — de playlist (jouw "database")
   - mappen `gifs/`, `muziek/`, `videos/`, `fotos/` — elk met een LEES MIJ-uitleg
   - `index.html`, `remote.html`, `verzoek.html` — de drie pagina's
3. Chrome opent automatisch met de speler. Klik **▶ Start het feest**.
4. Laat het zwarte consolevenster open staan — dat is de server. Sluiten = jukebox stopt.

> **Windows SmartScreen**: bij de eerste start mogelijk een blauwe waarschuwing (onbekende uitgever). Kies "Meer informatie" → "Toch uitvoeren".
> **Firewall**: sta toegang toe voor **privénetwerken**, anders werkt de telefoonbediening niet.

## 📖 Handleiding

### De speler (beamer/tv)

Open `http://localhost:8765` (gebeurt automatisch). Sneltoetsen:

| Toets | Actie |
|---|---|
| `Spatie` | Pauze / afspelen |
| `→` / `←` | Volgende / vorige nummer |
| `P` | Playlist tonen/verbergen |
| `F` | Volledig scherm |

De playlist staat rechts en is inklapbaar via het handvat op de rand. Afgespeelde nummers worden doorgestreept (alleen wat écht gespeeld is), het huidige nummer is gemarkeerd. Gele nummers = video-ID nog niet opgezocht; dat gebeurt automatisch bij afspelen, of in één keer via ⚙ → "Alle video's vooraf opzoeken".

### Nummers toevoegen

In het invoerveld van de playlist (of via de bediening):

- **🔍 Zoeken** → typ een zoekterm en druk op Enter of 🔍: je krijgt de top-resultaten van YouTube én Spotify en kiest zelf welke versie je toevoegt. (Spotify-zoeken vereist een gratis API-sleutel — zie `spotify-api.txt` naast de exe; YouTube-zoeken werkt altijd.)
- **YouTube-link** plakken → titel wordt automatisch opgehaald
- **Spotify-tracklink** plakken → wordt via de Spotify-speler afgespeeld
- **"Artiest - Titel"** typen → de beste YouTube-clip wordt bij afspelen gezocht
- **🎵 MP3's-knop** → leest alle bestanden uit de map `muziek/` in
- **⤒ Import** → leest een m3u/m3u8-bestand in (ook met YouTube/Spotify-links)
- **⤓ Export** → slaat de playlist op als m3u8

### Bediening op afstand (back-end)

Open op je telefoon (zelfde wifi) het adres uit het consolevenster:

```
http://<jouw-pc-ip>:8765/remote.html
```

Je ziet live wat er speelt, kunt skippen, pauzeren, shufflen, nummers toevoegen/verwijderen/herordenen/zoeken en direct een nummer starten (tik erop). Onderaan staan snelle schakelaars én de knop **⚙ Alle instellingen**: daarmee bedien je vanaf je telefoon élke instelling van de speler — feestnaam, titel-banner, scrolltekst, funny mode, alle visuals en plugins, fade, verzoeknummers, berichtjes, QR, Hue-effecten, plus acties zoals "alle video's vooraf opzoeken". Alles wordt direct doorgevoerd op de beamer en de tv.

### Verzoeknummers voor gasten

Zet in ⚙ **"🎤 Verzoeknummers door gasten"** aan en deel dit adres (bijv. als QR-code):

```
http://<jouw-pc-ip>:8765/verzoek.html
```

Gasten typen een artiest of titel en krijgen **echte zoekresultaten** van YouTube en Spotify om uit te kiezen — ze kunnen dus geen niet-bestaand nummer insturen. Ze kunnen alleen insturen, niet skippen of verwijderen.

Standaard belandt elk verzoek in een **goedkeuringswachtrij** op de telefoonbediening: je ziet titel en bron, met ✓ toevoegen of ✕ weigeren (de telefoon trilt bij een nieuw verzoek). Zet **"Automatisch toevoegen"** aan (of het knopje ⚡ Auto-verzoek) en verzoeken gaan direct de playlist in.

Op dezelfde pagina kunnen gasten ook een **berichtje** achterlaten (met optionele naam) dat als tv-stijl balk onderin de beamer verschijnt — zet daarvoor **"💬 Berichtjes door gasten"** aan. Meerdere berichtjes worden na elkaar getoond (12 s per stuk, met aflopend tijdsbalkje).

Handig: zet **"🔳 QR-code op het scherm"** aan; de speler toont dan rechtsonder een scanbare QR-code die rechtstreeks naar de gastenpagina leidt — geen adres overtypen nodig.

### Tweede scherm: beeld-modus

Wil je de visuals óók op een tv of tablet, terwijl het **geluid gewoon op de pc blijft**? Open daar dan de beeld-modus:

```
http://<jouw-pc-ip>:8765/display
```

Deze gedempte weergave volgt de pc live: zelfde nummer, zelfde visuals, gastberichten en banners — maar stuurt zelf niets aan. Werkt in elke browser op een smart-tv of tablet.

### Instellingen (⚙)

| Instelling | Omschrijving |
|---|---|
| Feestnaam | Naam van het feestvarken; werkt door in titel, teksten en export. `{naam}` is bruikbaar als invoegveld in de scrolltekst |
| Titel groot in beeld | Artiest + titel groot bij elk nummer, met instelbare duur en autofade |
| Scrolltekst | Doorlopende feesttekst bovenin, eigen tekst en snelheid |
| 😜 Funny mode | Wisselende feestteksten + zwevende emoji's en GIF's (formaat en GIF-aandeel instelbaar) |
| Funny teksten | Zelf te bewerken (ook via `teksten.txt`) en uit te breiden met de 🎲 Genereer-knop |
| 🐱 Dansende kat | Kat-visualizer; danst op de echte beat bij mp3's. Gebruikt een katten-GIF uit `gifs/` (bestandsnaam met "cat"), anders de ingebouwde getekende kat |
| Kat volledig scherm / 📸 Fotoshow | Visuals tijdens mp3/Spotify; wisselen elke 20 s willekeurig |
| 🌈 Milkdrop | Winamp-visualizer aan/uit; wisselt elke 30 s van preset (echte audio bij mp3) |
| 🧩 Visual-plugins | Per plugin aan/uit te vinken; eigen plugins in `visuals/` (zie LEES MIJ daar voor de API) |
| Formaat gif-visual | Grootte van de GIF's in de stage-visual |
| Ondertiteling (CC) | Standaard uit; aan = YouTube bepaalt |
| 🔊 Fade in/uit | Zachte volume-overgang tussen nummers, instelbare duur (YouTube en mp3; Spotify niet) |
| 🎤 Verzoeknummers | Gastenpagina aan/uit |
| ⚡ Automatisch toevoegen | Uit = verzoeken eerst goedkeuren op de telefoon; aan = direct in de playlist |
| 💬 Berichtjes door gasten | Gastberichten op het scherm aan/uit |
| 🔳 QR-code op het scherm | Scanbare link naar de gastenpagina (rechtsonder in beeld) |
| 🌐 Netwerkadres | Bij meerdere netwerkadressen kies je welk adres QR en links gebruiken (eenmalige vraag bij start) |
| 💡 Philips Hue | Bridge zoeken/koppelen, lampen kiezen, effect (cyclus/pulserend/rustig), tempo, helderheid, flits |
| Alle video's vooraf opzoeken | Zoekt alle ontbrekende video-ID's in één keer op |
| Reset afgespeeld | Wist de doorgestreepte markeringen |

### DJ-stem (Piper)

De virtuele DJ praat met Piper: een lokale, gratis, **offline** neurale stem. Eenmalig installeren:

1. Download `piper_windows_amd64.zip` van [github.com/rhasspy/piper/releases](https://github.com/rhasspy/piper/releases) en pak de inhoud uit in de map `piper` (naast de exe), zodat er `piper.exe` staat.
2. Download één of meer stemmen (`.onnx` + `.onnx.json`) van [huggingface.co/rhasspy/piper-voices](https://huggingface.co/rhasspy/piper-voices/tree/main/nl) en zet ze óók in de map `piper`. Neem ook een Engelse stem (bijv. `en_US-lessac-medium`) voor Engelse titels.
3. Herstart de Jukebox en kies in ⚙ → **Virtuele DJ** je stemmen. Met **🔁 Vergelijk alle stemmen** hoor je ze na elkaar.

Tips voor een natuurlijk geluid:

- **Stem**: de Belgische `nl_BE-nathalie-medium` en `nl_BE-rdh-medium` klinken het best. `nl_NL-mls` is getraind op audioboeken en doet het slecht bij korte zinnen; `low`/`x_low` klinken robotachtig.
- **Intonatie** op *Levendig* en **Stemklank** op *Radio-DJ + lichte galm* maken het grootste verschil.
- **DJ-teksten**: korte zinnen met komma's en een uitroepteken klinken beter dan lange zinnen.
- Nieuwere stembestanden van HuggingFace bevatten fonemen waar de klassieke `piper.exe` op crasht; de jukebox repareert dat automatisch (opgeschoonde kopie in `piper/cache`).
- Opnames worden gecachet in `piper/cache`; **🧹 Cache legen** ruimt ze op.

Zonder Piper blijft de DJ stil (er is geen browserstem meer).

### Claude als DJ (met je Claude-abonnement)

1. Installeer Claude Code (zit ook in de Claude-desktopapp) en log in met je Claude-account: open een terminal, typ `claude` en daarna `/login`.
2. Zet in ⚙ → **Virtuele DJ** → **Claude als DJ** aan, kies de vrijheid (alleen aankondigen / ook de volgorde / volledige DJ) en schrijf een korte opdracht ("Lola wordt 40, veel jaren 80, geen hardstyle").
3. Bij elk nieuw nummer (instelbaar) doet Claude een ronde van ~30 s: feest bekijken, wachtrij bijsturen en aankondigingen schrijven, die de DJ-stem uitspreekt.

De jukebox start Claude Code op je eigen pc met alléén een kleine jukebox-MCP-server (geen bestanden, shell of andere MCP-servers) en een geheime sleutel per ronde. Het verbruik telt mee voor de limieten van je Claude-abonnement; Haiku is zuinig. Lukt een ronde niet, dan valt de DJ terug op de vaste zinnen.

**Opbouw van de avond.** Zet bij Claude als DJ **🌙 Opbouw van de avond** aan en vul begin, piek, einde en een afsluiter in (bijv. 20:00 / 23:00 / 01:00, "Guus Meeuwis - Het Is Een Nacht"). Claude krijgt elke ronde de fase (opwarmen, opbouw, piek, afbouw, afsluiter) en per nummer hoe de gasten reageerden: live reacties, skip-stemmen, weggestemd of vroeg overgeslagen. Het afsluitnummer zet hij tegen de eindtijd vooraan en kondigt hij aan als laatste nummer.

**Namen nakijken en weetjes.** YouTube-titels en bestandsnamen zijn vaak rommelig ("Beggin' - Måneskin (Lyrics) 🎵"). Met **Namen nakijken** aan zoekt Claude elk nummer op in MusicBrainz en Wikipedia (via de jukebox zelf), legt de officiële artiest en titel vast en, waar nodig, hoe de stem ze moet uitspreken ("AC/DC" → "ee see dee see", "Måneskin" → "Moneskin"). Met **🔤 Laat Claude de namen in de lijst nakijken** doet hij de hele lijst vooraf (12 per keer; dit werkt ook als "Claude als DJ" uit staat). Alles komt in `namen.json` naast de exe, dus elk nummer wordt maar één keer opgezocht; ook de vaste DJ-zinnen gebruiken de nagekeken namen.
Met **Weetjes** op *soms* of *vaak* vertelt de DJ bij de aankondiging of de afkondiging ("Dat was «Golden Earring»! …") een kort feitje, zoals "«Radar Love» stond in 1973 3 weken op 1 in de Top 40." — nooit midden in een nummer. Een weetje mag alleen uit de Wikipedia/MusicBrainz-gegevens komen die Claude in dezelfde ronde voor dat nummer heeft opgezocht, en de jukebox weigert weetjes met getallen die niet in die bron staan.

### Nog natuurlijker: XTTS-v2 (NVIDIA-videokaart)

1. Open de map `xtts` naast de exe en dubbelklik op `installeer-xtts.bat` (ca. 6 GB, 10–30 min; alles blijft in die map). Het script vraagt je akkoord met de licentie van het model (Coqui Public Model License: alleen niet-commercieel gebruik).
2. Kies in ⚙ → **Virtuele DJ** → **Stem-engine: XTTS-v2**. De jukebox start de XTTS-server zelf (log: `xtts\xtts.log`) en praat met Piper zolang XTTS opstart of niet beschikbaar is.
3. Probeer stemmen met **▶ Probeer** en **⏭**. Eigen stem klonen: zet een schone opname van 6–30 s als `.wav` in `xtts\stemmen`.

### De mappen

| Map | Doel |
|---|---|
| `muziek/` | Eigen audiobestanden (mp3/m4a/ogg/flac). "Artiest - Titel.mp3" wordt herkend |
| `gifs/` | Feest-GIF's voor funny mode en visuals. GIF's met "cat" in de naam doen mee als dansende kat |
| `videos/` | Korte filmpjes (mp4/webm); spelen als achtergrond (zonder geluid) bij mp3/Spotify |
| `fotos/` | Foto's voor de fotoshow |
| `selfies/` | Door gasten ingestuurde selfies (automatisch in de fotoshow) |
| `visuals/` | Visual-plugins (.js) die meedraaien in de rotatie; zes stuks meegeleverd, eigen plugins toevoegen kan |

Bestanden toevoegen kan gewoon terwijl de jukebox draait.

## ⚠️ Goed om te weten

- **Internet vereist** voor YouTube en Spotify; eigen mp3's en visuals werken lokaal.
- **Spotify**: volledige nummers vereisen dat je in de browser bent ingelogd met Spotify **Premium**; anders speelt een preview van 30 seconden.
- **Reclame**: de ingesloten YouTube-speler toont weinig advertenties; een adblocker in Chrome werkt ook op de jukebox (check dat hij aanstaat voor localhost). YouTube Premium is de enige 100%-garantie.
- **Beveiliging**: de server luistert op je lokale netwerk zodat telefoons kunnen verbinden. Iedereen op je wifi kan de bediening openen — op een feestje vaak juist gezellig, maar wees je ervan bewust.
- De playlist staat in `tracks.json` (gewone JSON) — handmatig te bewerken als de jukebox uit staat.

## 🔧 Zelf bouwen

Vereist [Go](https://go.dev) 1.21+. Het project gebruikt Go-modules (`go.mod`), dus bouw met `.` (niet `main.go`):

```bash
go mod download
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -o Jukebox.exe .
```

De native systeem-audio-processor (`audio_windows.go`, WASAPI-loopback via `github.com/moutend/go-wca`) compileert mee zonder cgo. Op niet-Windows valt hij terug op een lege stub (`audio_other.go`), zodat het project overal bouwt.

De drie HTML-pagina's in `assets/` worden in de .exe ge-embed en bij de eerste start uitgepakt (bestaande bestanden worden nooit overschreven — een los `index.html` naast de .exe heeft dus voorrang, handig voor eigen aanpassingen).

## 🏗️ Architectuur

```
Jukebox.exe (Go)
├── Webserver op poort 8765 (0.0.0.0)
│   ├── index.html    → speler (front-end, beamer)
│   ├── remote.html   → bediening (back-end, telefoon)
│   └── verzoek.html  → gastenpagina
├── /mcp, /aidj/*  → Claude als DJ (alleen lokaal, sleutel per ronde); namen.json
├── /resolve   → zoekt YouTube video-ID's
├── /oembed, /spoembed → titels ophalen
├── /save      → playlist opslaan (tracks.json)
├── /giflist, /mp3list, /vidlist, /fotolist → mappen uitlezen
├── /hue, /huediscover → Philips Hue proxy (alleen lokale IP's)
└── /events, /cmd → live berichtenbus (SSE) tussen speler en bediening
```

---

*Gebouwd met hulp van Claude (Anthropic) — veel feestplezier! 🥳*
