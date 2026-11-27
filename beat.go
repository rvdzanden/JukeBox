package main

// Beat-tracker voor het systeemgeluid (platform-onafhankelijke DSP, zodat hij
// ook op Linux getest kan worden).
//
//   1. Drie filterbanden (bas < 150 Hz, mid 300–2500 Hz, hoog > 5 kHz).
//   2. Per 10 ms de energie per band; de "onset-curve" is de stijging van de
//      log-energie (vooral de bas = de kick).
//   3. Tempo: autocorrelatie van de onset-curve over ~8 s met een lichte voorkeur
//      rond 120 BPM, daarna verfijnd met een kamfilter op 0,05 frame nauwkeurig.
//   4. Fase: kamfilter over de laatste ~4 s, rustig bijgestuurd (PLL).
//   5. Resultaat: BPM, zekerheid en het tijdstip van de laatste beat. Clients
//      berekenen daarmee zelf vloeiend de fase, en weten dus van tevoren wanneer
//      de volgende tel valt.

import (
	"math"
	"sync"
	"time"
)

const (
	btFPS    = 100  // onset-frames per seconde (hop 10 ms)
	btHist   = 1024 // ~10 s geschiedenis
	btTempoW = 800  // venster voor tempo (8 s)
	btPhaseW = 400  // venster voor fase (4 s)
	btMinBPM = 70.0
	btMaxBPM = 190.0
)

type BeatState struct {
	BPM    float64 // 0 = onbekend
	Conf   float64 // 0..1
	Period float64 // ms
	Last   float64 // unix-ms van de laatst (voorspelde) beat
	E      float64 // totale energie 0..1 (AGC)
	Bass   float64 // 0..1
	Mid    float64
	High   float64
	Silent bool
}

type BeatTracker struct {
	mu sync.Mutex
	sr float64

	hop, cnt   int
	bl1, bl2   *biquad // bas: 2x lowpass
	mh, ml     *biquad // mid: highpass + lowpass
	hh1, hh2   *biquad // hoog: 2x highpass
	sb, sm, sh float64 // kwadratensommen in deze hop

	prevL [3]float64
	osf   []float64 // ringbuffer onset-curve
	osfB  []float64 // alleen de bas (kick), voor de halve/dubbele-tempo-check
	frame int       // totaal aantal frames
	lvl   [4]float64
	agc   [4]float64
	quiet int // frames stil achter elkaar

	// tempo/fase
	period    float64 // in frames
	bpm, conf float64
	cand      float64
	candN     int
	lastBeatF float64 // frame-index (float) van de laatste beat
	outD      float64 // laatste grote afwijking (uitschieter-filter)
	outN      int
	lastWall  time.Time
	lastWallF int
}

func NewBeatTracker(sr float64) *BeatTracker {
	t := &BeatTracker{sr: sr, osf: make([]float64, btHist), osfB: make([]float64, btHist)}
	t.hop = int(math.Round(sr / btFPS))
	t.bl1, t.bl2 = newLowpass(sr, 150, 0.707), newLowpass(sr, 150, 0.707)
	t.mh, t.ml = newHighpass(sr, 300, 0.707), newLowpass(sr, 2500, 0.707)
	t.hh1, t.hh2 = newHighpass(sr, 5000, 0.707), newHighpass(sr, 5000, 0.707)
	for i := range t.agc {
		t.agc[i] = 1e-6
	}
	return t
}

func newLowpass(sr, f0, q float64) *biquad {
	w := 2 * math.Pi * f0 / sr
	c, s := math.Cos(w), math.Sin(w)
	a := s / (2 * q)
	a0 := 1 + a
	return &biquad{b0: (1 - c) / 2 / a0, b1: (1 - c) / a0, b2: (1 - c) / 2 / a0, a1: -2 * c / a0, a2: (1 - a) / a0}
}

// Process verwerkt mono-samples (-1..1). now = tijdstip van het láátste sample.
func (t *BeatTracker) Process(x []float32, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, v := range x {
		f := float64(v)
		b := t.bl2.run(t.bl1.run(f))
		m := t.ml.run(t.mh.run(f))
		h := t.hh2.run(t.hh1.run(f))
		t.sb += b * b
		t.sm += m * m
		t.sh += h * h
		t.cnt++
		if t.cnt >= t.hop {
			t.endFrame()
		}
	}
	t.lastWall, t.lastWallF = now, t.frame
}

func (t *BeatTracker) endFrame() {
	n := float64(t.cnt)
	e := [3]float64{t.sb / n, t.sm / n, t.sh / n}
	t.sb, t.sm, t.sh, t.cnt = 0, 0, 0, 0

	// onset: stijging van de log-energie, bas het zwaarst
	w := [3]float64{1.0, 0.55, 0.35}
	var on, onB float64
	for i := 0; i < 3; i++ {
		l := math.Log10(e[i] + 1e-9)
		if d := l - t.prevL[i]; d > 0 {
			on += w[i] * d
			if i == 0 {
				onB = d
			}
		}
		t.prevL[i] = 0.6*l + 0.4*t.prevL[i] // licht gladgestreken referentie
	}
	t.osf[t.frame%btHist] = on
	t.osfB[t.frame%btHist] = onB
	t.frame++

	// niveaus met automatische versterking (langzaam zakkend maximum)
	tot := e[0] + e[1] + e[2]
	vals := [4]float64{tot, e[0], e[1], e[2]}
	for i, v := range vals {
		if v > t.agc[i] {
			t.agc[i] = v
		} else {
			t.agc[i] = math.Max(t.agc[i]*0.9993, 1e-7)
		}
		lv := math.Sqrt(v / t.agc[i])
		if lv > t.lvl[i] {
			t.lvl[i] = 0.5*t.lvl[i] + 0.5*lv
		} else {
			t.lvl[i] = 0.82*t.lvl[i] + 0.18*lv
		}
	}
	if tot < 1e-7 {
		t.quiet++
	} else {
		t.quiet = 0
	}

	if t.frame%50 == 0 && t.frame >= 300 {
		t.estimateTempo()
	}
	if t.frame%10 == 0 && t.period > 0 && t.frame >= 200 {
		t.estimatePhase()
	}
}

// o geeft de onset-waarde op (fractionele) frame-positie f, lineair geïnterpoleerd.
func (t *BeatTracker) o(f float64) float64 {
	if f < 0 || f > float64(t.frame-1) || float64(t.frame)-f >= btHist-1 {
		return 0
	}
	i := int(f)
	fr := f - float64(i)
	a := t.osf[i%btHist]
	b := t.osf[(i+1)%btHist]
	return a + (b-a)*fr
}

func bpmPrior(bpm float64) float64 {
	x := math.Log2(bpm / 120)
	return math.Exp(-0.5 * (x / 1.1) * (x / 1.1))
}

func (t *BeatTracker) estimateTempo() {
	W := btTempoW
	if t.frame < W {
		W = t.frame
	}
	start := t.frame - W
	seg := make([]float64, W)
	var mean float64
	for i := 0; i < W; i++ {
		seg[i] = t.osf[(start+i)%btHist]
		mean += seg[i]
	}
	mean /= float64(W)
	var energy float64
	for i := range seg {
		seg[i] -= mean
		energy += seg[i] * seg[i]
	}
	if energy < 1e-9 || t.quiet > 100 {
		t.conf *= 0.8
		return
	}
	minLag := int(math.Floor(60 * btFPS / btMaxBPM))
	maxLag := int(math.Ceil(60 * btFPS / btMinBPM))
	ac := make([]float64, 2*maxLag+2)
	for L := minLag / 2; L < len(ac) && L < W; L++ {
		var s float64
		for i := L; i < W; i++ {
			s += seg[i] * seg[i-L]
		}
		ac[L] = s / float64(W-L)
	}
	bestL, best := 0, -1e18
	scores := make([]float64, maxLag+1)
	var sum, sum2 float64
	cnt := 0
	for L := minLag; L <= maxLag; L++ {
		sc := ac[L]
		if 2*L < len(ac) {
			sc += 0.5 * ac[2*L]
		}
		if L%2 == 0 {
			sc += 0.25 * ac[L/2] // sterke achtsten versterken de beat licht
		}
		sc *= bpmPrior(60 * btFPS / float64(L))
		scores[L] = sc
		sum += sc
		sum2 += sc * sc
		cnt++
		if sc > best {
			best, bestL = sc, L
		}
	}
	if bestL == 0 {
		return
	}
	m := sum / float64(cnt)
	sd := math.Sqrt(math.Max(sum2/float64(cnt)-m*m, 1e-18))
	conf := math.Min(1, math.Max(0, (best-m)/sd/6))

	// verfijnen: kamfilter met fractionele periode rond de beste lag
	p := t.refinePeriod(float64(bestL)-1, float64(bestL)+1)
	// Halve-tempo-valkuil: liggen er midden tussen de tellen bijna even sterke
	// klappen, dan is het echte tempo dubbel zo hoog (bv. drum & bass 174 i.p.v. 87).
	if 2*60*btFPS/p <= 185 {
		end := float64(t.frame - 1)
		n := int(float64(btTempoW) / p)
		ph := t.bestPhase(p, n)
		on := t.combArr(t.osfB, end-ph, p, n)
		off := t.combArr(t.osfB, end-ph-p/2, p, n)
		if on > 0 && off >= 0.8*on {
			p /= 2
		}
	}
	// Omgekeerd: te snel gekozen (bv. 180 door hihats op de achtsten bij hiphop op 90)?
	// Dan valt de kick duidelijk minder op de oneven tellen dan op de even tellen.
	if 60*btFPS/p > 150 && 60*btFPS/(2*p) >= btMinBPM {
		end := float64(t.frame - 1)
		n2 := int(float64(btTempoW) / (2 * p))
		ph2 := t.bestPhaseArr(t.osfB, 2*p, n2)
		on := t.combArr(t.osfB, end-ph2, 2*p, n2)
		off := t.combArr(t.osfB, end-ph2-p, 2*p, n2)
		if on > 0 && off < 0.5*on {
			p *= 2
		}
	}
	newBPM := 60 * btFPS / p

	switch {
	case t.bpm == 0:
		t.setTempo(p, conf)
	case math.Abs(newBPM-t.bpm)/t.bpm < 0.03:
		t.period = 0.75*t.period + 0.25*p
		t.bpm = 60 * btFPS / t.period
		t.conf = 0.7*t.conf + 0.3*conf
		t.candN = 0
	default:
		if t.cand != 0 && math.Abs(newBPM-t.cand)/t.cand < 0.03 {
			t.candN++
		} else {
			t.cand, t.candN = newBPM, 1
		}
		if t.candN >= 3 || t.conf < 0.15 { // 1,5 s achter elkaar hetzelfde nieuwe tempo: wisselen
			t.setTempo(p, conf)
			t.candN = 0
		} else {
			t.conf *= 0.9
		}
	}
}

func (t *BeatTracker) setTempo(p, conf float64) {
	t.period, t.bpm, t.conf = p, 60*btFPS/p, conf
	t.lastBeatF = 0 // fase opnieuw bepalen
}

// combScore: som van onsets op beat-posities terug in de tijd vanaf frame 'end'.
func (t *BeatTracker) combScore(end, period float64, n int) float64 {
	var s, w float64 = 0, 1
	for k := 0; k < n; k++ {
		f := end - float64(k)*period
		// klein venster: piek mag een frame naast de rasterpositie liggen
		v := math.Max(t.o(f), 0.6*math.Max(t.o(f-1), t.o(f+1)))
		s += w * v
		w *= 0.93
	}
	return s
}

func (t *BeatTracker) bestPhaseArr(arr []float64, p float64, n int) float64 {
	end := float64(t.frame - 1)
	bestPh, best := 0.0, -1.0
	for ph := 0.0; ph < p; ph += 0.5 {
		if sc := t.combArr(arr, end-ph, p, n); sc > best {
			best, bestPh = sc, ph
		}
	}
	return bestPh
}

func (t *BeatTracker) combArr(arr []float64, end, period float64, n int) float64 {
	var s float64
	for k := 0; k < n; k++ {
		f := end - float64(k)*period
		best := 0.0
		for d := -1.0; d <= 1; d++ { // kick mag een frame naast het raster vallen
			g := f + d
			if g < 0 || g > float64(t.frame-1) || float64(t.frame)-g >= btHist-1 {
				continue
			}
			best = math.Max(best, arr[int(g)%btHist])
		}
		s += best
	}
	return s
}

func (t *BeatTracker) refinePeriod(lo, hi float64) float64 {
	bestP, best := (lo+hi)/2, -1.0
	end := float64(t.frame - 1)
	for p := lo; p <= hi; p += 0.05 {
		n := int(float64(btTempoW) / p)
		// beste fase voor deze periode
		var bs float64
		for ph := 0.0; ph < p; ph += 1 {
			if sc := t.combScore(end-ph, p, n); sc > bs {
				bs = sc
			}
		}
		if bs > best {
			best, bestP = bs, p
		}
	}
	return bestP
}

func (t *BeatTracker) bestPhase(p float64, n int) float64 {
	end := float64(t.frame - 1)
	bestPh, best := 0.0, -1.0
	for ph := 0.0; ph < p; ph += 0.5 {
		if sc := t.combScore(end-ph, p, n); sc > best {
			best, bestPh = sc, ph
		}
	}
	return bestPh
}

func (t *BeatTracker) estimatePhase() {
	p := t.period
	end := float64(t.frame - 1)
	n := int(float64(btPhaseW) / p)
	measured := end - t.bestPhase(p, n) // frame van de meest recente beat volgens de meting
	if t.lastBeatF == 0 {
		t.lastBeatF = measured
		return
	}
	// voorspelde laatste beat (raster doorgetrokken) en het verschil met de meting
	pred := t.lastBeatF + math.Floor((end-t.lastBeatF)/p)*p
	d := measured - pred
	if d > p/2 {
		d -= p
	} else if d < -p/2 {
		d += p
	}
	if math.Abs(d) > p/6 {
		// Grote afwijking: meestal één meting op een basnoot of hihat tussen de tellen.
		// Pas bijsturen als hij drie keer achter elkaar hetzelfde zegt (echte verschuiving).
		if t.outN > 0 && math.Abs(d-t.outD) < p/8 {
			t.outN++
		} else {
			t.outD, t.outN = d, 1
		}
		if t.outN >= 3 {
			t.lastBeatF = pred + d
			t.outN = 0
		} else {
			t.lastBeatF = pred
		}
		return
	}
	t.outN = 0
	t.lastBeatF = pred + 0.25*d
}

// State geeft de huidige toestand, met de laatste beat in wandkloktijd.
func (t *BeatTracker) State() BeatState {
	t.mu.Lock()
	defer t.mu.Unlock()
	st := BeatState{E: clamp01(t.lvl[0]), Bass: clamp01(t.lvl[1]), Mid: clamp01(t.lvl[2]), High: clamp01(t.lvl[3])}
	st.Silent = t.quiet > 60
	if st.Silent {
		st.E, st.Bass, st.Mid, st.High = 0, 0, 0, 0
	}
	if t.period <= 0 || t.lastBeatF == 0 || t.lastWall.IsZero() {
		return st
	}
	st.BPM = t.bpm
	st.Conf = t.conf
	if st.Silent {
		st.Conf = 0
	}
	st.Period = t.period * 1000 / btFPS
	// laatste beat <= laatste frame, omgerekend naar wandklok
	end := float64(t.lastWallF)
	last := t.lastBeatF + math.Floor((end-t.lastBeatF)/t.period)*t.period
	ms := float64(t.lastWall.UnixNano())/1e6 - (end-last)*1000/btFPS
	st.Last = ms - 9 // een onset wordt ~1 frame na de klap gemeten: daarvoor corrigeren
	return st
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
