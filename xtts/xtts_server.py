# XTTS-v2 spraakserver voor de Party JukeBox.
#
# Draait het XTTS-v2-model (Coqui) op de GPU en levert WAV-audio aan de jukebox.
# De jukebox start deze server zelf als de DJ-engine op "XTTS" staat; handmatig
# starten kan ook met start-xtts.bat.
#
#   GET  /health  -> {"ok":bool,"loading":bool,"device":..,"speakers":[..],"custom":[..]}
#   POST /tts     {"text":..,"lang":"nl","speaker":"Ana Florence" | "eigen:mijnstem.wav",
#                  "temperature":0.75,"speed":1.0}  -> audio/wav (24 kHz, 16-bit mono)
#
# Eigen stem klonen: zet een schone opname (6-30 s, alleen spraak, geen muziek) als
# .wav in de map "stemmen" naast dit script. Kies hem daarna in de jukebox.
#
# Licentie: het XTTS-v2-model valt onder de Coqui Public Model License (alleen
# niet-commercieel gebruik). Bij de eerste download vraagt het model om akkoord.

import argparse
import io
import json
import os
import sys
import threading
import time
import traceback
import wave
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

HERE = os.path.dirname(os.path.abspath(__file__))
VOICE_DIR = os.path.join(HERE, "stemmen")
MODEL_NAME = "tts_models/multilingual/multi-dataset/xtts_v2"
SAMPLE_RATE = 24000

state = {"ok": False, "loading": True, "error": "", "device": "", "speakers": [], "started": time.time()}
model = None
gen_lock = threading.Lock()
latent_cache = {}  # pad+mtime -> (gpt_cond_latent, speaker_embedding)


# spraakherkenning (Whisper) om meezingteksten gelijk te zetten; pas geladen bij het eerste verzoek
stt = {"model": None, "lock": threading.Lock(), "error": ""}
STT_MODEL = os.environ.get("JUKEBOX_WHISPER", "small")


def stt_transcribe(wav, lang):
    import numpy as np
    try:
        import whisper
    except ImportError:
        raise RuntimeError("Whisper is niet geïnstalleerd (installeer-whisper.bat)")
    with stt["lock"]:
        if stt["model"] is None:
            import torch
            dev = "cuda" if torch.cuda.is_available() else "cpu"
            t0 = time.time()
            stt["model"] = whisper.load_model(STT_MODEL, device=dev, download_root=os.path.join(HERE, "model", "whisper"))
            stt["dev"] = dev
            log("Whisper '%s' geladen op %s in %.1fs" % (STT_MODEL, dev, time.time() - t0))
        with wave.open(io.BytesIO(wav)) as w:
            if w.getframerate() != 16000 or w.getnchannels() != 1 or w.getsampwidth() != 2:
                raise RuntimeError("verwacht 16 kHz mono 16-bit")
            audio = np.frombuffer(w.readframes(w.getnframes()), dtype=np.int16).astype(np.float32) / 32768.0
        t0 = time.time()
        with gen_lock:   # niet tegelijk met XTTS op de videokaart
            res = stt["model"].transcribe(audio, word_timestamps=True, condition_on_previous_text=False,
                                          temperature=0.0, fp16=(stt["dev"] == "cuda"), language=lang or None,
                                          no_speech_threshold=0.5, verbose=None)
        words = []
        for seg in res.get("segments", []):
            for x in seg.get("words", []) or []:
                words.append({"w": x["word"].strip(), "s": round(float(x["start"]), 2), "e": round(float(x["end"]), 2),
                              "p": round(float(x.get("probability", 0)), 2)})
        log("stt %.2fs  [%s] %d woorden: %s" % (time.time() - t0, res.get("language"), len(words), res.get("text", "")[:80]))
        return {"lang": res.get("language"), "words": words}


def log(*a):
    print(time.strftime("[%H:%M:%S]"), *a, flush=True)


def list_custom():
    if not os.path.isdir(VOICE_DIR):
        return []
    return sorted(f for f in os.listdir(VOICE_DIR) if f.lower().endswith((".wav", ".mp3", ".flac", ".ogg")))


def download_model():
    from TTS.utils.manage import ModelManager
    res = ModelManager().download_model(MODEL_NAME)
    path = res[0] if isinstance(res, (tuple, list)) else res
    path = str(path)
    if not os.path.isdir(path):
        path = os.path.dirname(path)
    return path


def load_model(fake):
    global model
    if fake:
        state.update(ok=True, loading=False, device="fake", speakers=["Test Speaker"])
        log("FAKE-modus: geen model, er worden testtonen gemaakt")
        return
    try:
        import torch
        from TTS.tts.configs.xtts_config import XttsConfig
        from TTS.tts.models.xtts import Xtts

        device = "cuda" if torch.cuda.is_available() else "cpu"
        if device == "cpu":
            log("LET OP: geen CUDA-GPU gevonden, XTTS draait op de CPU (traag).")
        log("Model laden…")
        path = download_model()
        cfg = XttsConfig()
        cfg.load_json(os.path.join(path, "config.json"))
        m = Xtts.init_from_config(cfg)
        m.load_checkpoint(cfg, checkpoint_dir=path, use_deepspeed=False)
        m.to(device)
        m.eval()
        model = m
        spk = []
        try:
            spk = sorted(m.speaker_manager.speakers.keys())
        except Exception:
            pass
        state.update(ok=True, loading=False, device=device, speakers=spk)
        if device == "cuda":
            log("Klaar op GPU:", torch.cuda.get_device_name(0), "-", len(spk), "ingebouwde stemmen")
        else:
            log("Klaar (CPU) -", len(spk), "ingebouwde stemmen")
        # opwarmen, zodat de eerste echte aankondiging niet traag is
        try:
            synth("Hallo.", "nl", spk[0] if spk else "", 0.7, 1.0)
        except Exception:
            pass
    except EOFError:
        # het model is nog niet gedownload/geaccepteerd en er is geen console om akkoord te vragen
        log("FOUT: model nog niet gedownload of licentie nog niet geaccepteerd: start installeer-xtts.bat")
        state.update(ok=False, loading=False, error="model nog niet gedownload of licentie niet geaccepteerd: start installeer-xtts.bat")
        time.sleep(2)
        os._exit(1)
    except Exception as e:
        traceback.print_exc()
        state.update(ok=False, loading=False, error=str(e))
        log("FOUT bij laden: %s - server stopt (de jukebox probeert het later opnieuw)" % e)
        time.sleep(2)
        os._exit(1)


def latents_for(speaker):
    import torch
    if speaker.startswith("eigen:"):
        p = os.path.join(VOICE_DIR, os.path.basename(speaker[6:]))
        if not os.path.isfile(p):
            raise ValueError("stemopname niet gevonden: " + p)
        key = p + "|" + str(os.path.getmtime(p))
        if key not in latent_cache:
            log("Stem klonen uit", os.path.basename(p))
            with torch.inference_mode():
                latent_cache[key] = model.get_conditioning_latents(audio_path=[p])
        return latent_cache[key]
    spk = model.speaker_manager.speakers
    if speaker not in spk:
        speaker = sorted(spk.keys())[0]
    gpt, emb = list(spk[speaker].values())[:2]  # zelfde volgorde als Xtts.synthesize()
    return gpt, emb


def synth(text, lang, speaker, temperature, speed):
    """Geeft 16-bit PCM-bytes (24 kHz mono)."""
    if model is None:  # fake-modus: korte toon per woord, handig om de koppeling te testen
        import math
        n = int(SAMPLE_RATE * (0.25 + 0.12 * len(text.split())))
        return b"".join(int(8000 * math.sin(2 * math.pi * 220 * i / SAMPLE_RATE)).to_bytes(2, "little", signed=True) for i in range(n))
    import numpy as np
    import torch
    gpt, emb = latents_for(speaker)
    with torch.inference_mode():
        out = model.inference(
            text, lang, gpt, emb,
            temperature=float(temperature), speed=float(speed),
            length_penalty=1.0, repetition_penalty=5.0, top_k=50, top_p=0.85,
            enable_text_splitting=True,
        )
    wav = np.asarray(out["wav"], dtype=np.float32)
    wav = np.clip(wav, -1.0, 1.0)
    return (wav * 32767).astype("<i2").tobytes()


def wav_bytes(pcm):
    buf = io.BytesIO()
    with wave.open(buf, "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(SAMPLE_RATE)
        w.writeframes(pcm)
    return buf.getvalue()


class Handler(BaseHTTPRequestHandler):
    def log_message(self, fmt, *args):
        pass

    def _json(self, code, obj):
        b = json.dumps(obj).encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    def do_GET(self):
        if self.path.startswith("/health"):
            out = dict(state)
            out["custom"] = list_custom()
            try:
                import importlib.util as iu
                out["whisper"] = bool(iu.find_spec("whisper"))
            except Exception:
                out["whisper"] = False
            self._json(200, out)
        else:
            self._json(404, {"error": "not found"})

    def do_POST(self):
        if self.path.startswith("/stt"):
            try:
                n = int(self.headers.get("Content-Length") or 0)
                wav = self.rfile.read(min(n, 8 * 1024 * 1024))
                lang = ""
                if "lang=" in self.path:
                    lang = self.path.split("lang=", 1)[1].split("&")[0][:5]
                return self._json(200, stt_transcribe(wav, lang))
            except Exception as e:
                traceback.print_exc()
                return self._json(200, {"error": str(e), "words": []})
        if not self.path.startswith("/tts"):
            return self._json(404, {"error": "not found"})
        if not state["ok"]:
            return self._json(503, {"error": "model nog niet klaar", "loading": state["loading"]})
        try:
            n = int(self.headers.get("Content-Length") or 0)
            req = json.loads(self.rfile.read(min(n, 65536)) or b"{}")
            text = str(req.get("text", "")).strip()[:600]
            if not text:
                return self._json(400, {"error": "geen tekst"})
            lang = str(req.get("lang") or "nl")[:5]
            speaker = str(req.get("speaker") or "")
            temp = min(1.2, max(0.1, float(req.get("temperature") or 0.75)))
            speed = min(1.6, max(0.6, float(req.get("speed") or 1.0)))
            t0 = time.time()
            with gen_lock:
                pcm = synth(text, lang, speaker, temp, speed)
            log("tts %.2fs  [%s] %s" % (time.time() - t0, lang, text[:70]))
            b = wav_bytes(pcm)
            self.send_response(200)
            self.send_header("Content-Type", "audio/wav")
            self.send_header("Content-Length", str(len(b)))
            self.end_headers()
            self.wfile.write(b)
        except Exception as e:
            traceback.print_exc()
            self._json(500, {"error": str(e)})


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--host", default="127.0.0.1")
    ap.add_argument("--port", type=int, default=8020)
    ap.add_argument("--download-only", action="store_true", help="alleen het model downloaden en stoppen")
    ap.add_argument("--fake", action="store_true", help="testmodus zonder model")
    a = ap.parse_args()
    os.makedirs(VOICE_DIR, exist_ok=True)
    if a.download_only:
        p = download_model()
        log("Model staat klaar in", p)
        return
    threading.Thread(target=load_model, args=(a.fake,), daemon=True).start()
    srv = ThreadingHTTPServer((a.host, a.port), Handler)
    log("XTTS-server luistert op http://%s:%d" % (a.host, a.port))
    try:
        srv.serve_forever()
    except KeyboardInterrupt:
        pass


if __name__ == "__main__":
    sys.exit(main())
