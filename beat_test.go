package main

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

// synthTrack maakt een simpel dance-nummer: kick op elke tel, snare op 2 en 4,
// hihats op de achtsten (eventueel met swing), een baslijn en wat ruis.
func synthTrack(sr, bpm, secs, offset, swing float64, seed int64) []float32 {
	return synthTrackK(sr, bpm, secs, offset, swing, seed, 1)
}

// kickEvery=2: kick alleen op tel 1 en 3 (hiphop/halftime-gevoel)
func synthTrackK(sr, bpm, secs, offset, swing float64, seed int64, kickEvery int) []float32 {
	r := rand.New(rand.NewSource(seed))
	n := int(sr * secs)
	out := make([]float64, n)
	beat := 60 / bpm
	add := func(t0 float64, f func(dt float64) float64, dur float64) {
		s0 := int(t0 * sr)
		for i := 0; i < int(dur*sr) && s0+i < n; i++ {
			if s0+i >= 0 {
				out[s0+i] += f(float64(i) / sr)
			}
		}
	}
	for k := 0; ; k++ {
		t := offset + float64(k)*beat
		if t > secs {
			break
		}
		if k%kickEvery == 0 {
			add(t, func(dt float64) float64 { // kick: zakkende sinus
				fr := 50 + 90*math.Exp(-dt*30)
				return 0.9 * math.Sin(2*math.Pi*fr*dt) * math.Exp(-dt*9)
			}, 0.35)
		}
		if k%2 == 1 {
			add(t, func(dt float64) float64 { return 0.35 * (r.Float64()*2 - 1) * math.Exp(-dt*22) }, 0.2)
		}
		for h := 0; h < 2; h++ {
			ht := t + float64(h)*beat/2
			if h == 1 {
				ht += swing * beat / 2
			}
			add(ht, func(dt float64) float64 {
				return 0.12 * (r.Float64()*2 - 1) * math.Exp(-dt*60) * math.Sin(2*math.Pi*9000*dt)
			}, 0.06)
		}
		bf := []float64{55, 55, 65.4, 49}[(k/4)%4]
		add(t+beat/2, func(dt float64) float64 { // baslijn: zachtere aanzet (~25 ms) dan een kick, zoals echt
			return 0.3 * math.Sin(2*math.Pi*bf*dt) * math.Exp(-dt*4) * math.Min(1, dt/0.025)
		}, beat/2)
	}
	res := make([]float32, n)
	for i, v := range out {
		res[i] = float32(math.Tanh(v+0.02*(r.Float64()*2-1)) * 0.8)
	}
	return res
}

func runTracker(t *testing.T, bpm, swing float64) (BeatState, float64) {
	sr := 48000.0
	offset := 0.137
	x := synthTrack(sr, bpm, 20, offset, swing, int64(bpm))
	tr := NewBeatTracker(sr)
	t0 := time.Unix(1_700_000_000, 0)
	chunk := int(sr / 100) // 10 ms-pakketjes zoals WASAPI
	for i := 0; i+chunk <= len(x); i += chunk {
		now := t0.Add(time.Duration(float64(i+chunk) / sr * float64(time.Second)))
		tr.Process(x[i:i+chunk], now)
	}
	st := tr.State()
	// fase-fout: afstand van de voorspelde laatste beat tot het echte raster
	beatMs := 60000 / bpm
	tBeat := (st.Last - float64(t0.UnixNano())/1e6) - offset*1000
	ph := math.Mod(tBeat, beatMs)
	if ph > beatMs/2 {
		ph -= beatMs
	}
	if ph < -beatMs/2 {
		ph += beatMs
	}
	return st, ph
}

func TestBeatTrackerTempos(t *testing.T) {
	for _, c := range []struct{ bpm, swing float64 }{
		{95, 0}, {124, 0}, {128, 0}, {128, 0.33}, {140, 0}, {174, 0},
	} {
		st, phErr := runTracker(t, c.bpm, c.swing)
		t.Logf("echt %.0f BPM (swing %.2f) -> gemeten %.2f BPM, zekerheid %.2f, fase-fout %+.1f ms", c.bpm, c.swing, st.BPM, st.Conf, phErr)
		if math.Abs(st.BPM-c.bpm)/c.bpm > 0.01 {
			t.Errorf("BPM %.2f wijkt af van %.0f", st.BPM, c.bpm)
		}
		if math.Abs(phErr) > 30 {
			t.Errorf("fase-fout %.1f ms te groot bij %.0f BPM", phErr, c.bpm)
		}
	}
}

func TestBeatTrackerSilence(t *testing.T) {
	tr := NewBeatTracker(48000)
	z := make([]float32, 480)
	now := time.Now()
	for i := 0; i < 300; i++ {
		tr.Process(z, now.Add(time.Duration(i)*10*time.Millisecond))
	}
	st := tr.State()
	if st.BPM != 0 || !st.Silent {
		t.Errorf("stilte: verwacht geen BPM, kreeg %+v", st)
	}
}

// Tempowissel (bv. DJ-overgang naar een sneller nummer) moet binnen enkele seconden gevolgd worden.
func TestBeatTrackerTempoChange(t *testing.T) {
	sr := 48000.0
	a := synthTrack(sr, 100, 14, 0.05, 0, 1)
	b := synthTrack(sr, 128, 12, 0.21, 0, 2)
	x := append(a, b...)
	tr := NewBeatTracker(sr)
	t0 := time.Unix(1_700_000_000, 0)
	chunk := int(sr / 100)
	var at []float64
	for i := 0; i+chunk <= len(x); i += chunk {
		tr.Process(x[i:i+chunk], t0.Add(time.Duration(float64(i+chunk)/sr*float64(time.Second))))
		if (i/chunk)%100 == 0 {
			at = append(at, tr.State().BPM)
		}
	}
	t.Logf("BPM per seconde: %.0f", at)
	if st := tr.State(); math.Abs(st.BPM-128) > 1.5 {
		t.Errorf("na wissel verwacht ~128, kreeg %.1f", st.BPM)
	}
}

func TestBeatTrackerHiphop(t *testing.T) {
	sr := 48000.0
	x := synthTrackK(sr, 90, 20, 0.08, 0.2, 9, 2)
	tr := NewBeatTracker(sr)
	t0 := time.Unix(1_700_000_000, 0)
	chunk := int(sr / 100)
	for i := 0; i+chunk <= len(x); i += chunk {
		tr.Process(x[i:i+chunk], t0.Add(time.Duration(float64(i+chunk)/sr*float64(time.Second))))
	}
	st := tr.State()
	beatMs := 60000 / 90.0
	ph := math.Mod((st.Last-float64(t0.UnixNano())/1e6)-80, beatMs)
	if ph > beatMs/2 {
		ph -= beatMs
	}
	t.Logf("hiphop 90 BPM (kick op 1 en 3) -> %.2f BPM, zekerheid %.2f, fase-fout %+.1f ms", st.BPM, st.Conf, ph)
	if math.Abs(st.BPM-90) > 1.5 {
		t.Errorf("verwacht ~90, kreeg %.1f", st.BPM)
	}
	if math.Abs(ph) > 30 {
		t.Errorf("beat ligt naast de tel: %.1f ms", ph)
	}
}
