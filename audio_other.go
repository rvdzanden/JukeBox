//go:build !windows

package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"sync/atomic"
	"time"
)

// Geen systeem-loopback buiten Windows. Voor tests: JUKEBOX_TESTWAV=<16-bit mono wav>
// speelt dat bestand in echte tijd af door de beat-tracker (begint bij de start).
var audioProcOn int32

func SetAudioProc(on bool) {
	if on {
		atomic.StoreInt32(&audioProcOn, 1)
	} else {
		atomic.StoreInt32(&audioProcOn, 0)
	}
}

func startLoopbackEnergy(cb func(BeatState)) {
	p := os.Getenv("JUKEBOX_TESTWAV")
	if p == "" {
		return
	}
	b, err := os.ReadFile(p)
	if err != nil || len(b) < 44 {
		return
	}
	sr := float64(binary.LittleEndian.Uint32(b[24:28]))
	pcm := b[44:]
	go func() {
		tr := NewBeatTracker(sr)
		chunk := int(sr / 100)
		start := time.Now()
		fmt.Printf("TESTWAV start %d\n", start.UnixMilli())
		buf := make([]float32, chunk)
		lastCb := time.Now()
		for i := 0; (i+chunk)*2 <= len(pcm); i += chunk {
			for j := 0; j < chunk; j++ {
				buf[j] = float32(int16(binary.LittleEndian.Uint16(pcm[(i+j)*2:]))) / 32768
			}
			due := start.Add(time.Duration(float64(i+chunk) / sr * float64(time.Second)))
			time.Sleep(time.Until(due))
			tr.Process(buf, time.Now())
			ringPush(buf, sr, time.Now())
			if time.Since(lastCb) >= 33*time.Millisecond {
				lastCb = time.Now()
				cb(tr.State())
			}
		}
	}()
}
