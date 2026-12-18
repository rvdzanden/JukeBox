//go:build windows

package main

import (
	"math"
	"sync/atomic"
	"time"
	"unsafe"

	ole "github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
)

var audioProcOn int32

// SetAudioProc zet de systeem-audio-processor aan of uit (vanuit de client).
func SetAudioProc(on bool) {
	if on {
		atomic.StoreInt32(&audioProcOn, 1)
	} else {
		atomic.StoreInt32(&audioProcOn, 0)
	}
}

// startLoopbackEnergy vangt het systeemgeluid ALLEEN op wanneer audioProcOn aanstaat
// en voert het aan de beat-tracker. cb krijgt ~30x per seconde de toestand.
func startLoopbackEnergy(cb func(BeatState)) {
	go func() {
		for {
			if atomic.LoadInt32(&audioProcOn) == 1 {
				loopbackOnce(cb)
				time.Sleep(500 * time.Millisecond)
			} else {
				time.Sleep(300 * time.Millisecond)
			}
		}
	}()
}

func loopbackOnce(cb func(BeatState)) {
	ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED)
	defer ole.CoUninitialize()

	var mmde *wca.IMMDeviceEnumerator
	if wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &mmde) != nil {
		return
	}
	defer mmde.Release()

	var mmd *wca.IMMDevice
	if mmde.GetDefaultAudioEndpoint(wca.ERender, wca.EConsole, &mmd) != nil {
		return
	}
	defer mmd.Release()

	var ac *wca.IAudioClient
	if mmd.Activate(wca.IID_IAudioClient, wca.CLSCTX_ALL, nil, &ac) != nil {
		return
	}
	defer ac.Release()

	var wfx *wca.WAVEFORMATEX
	if ac.GetMixFormat(&wfx) != nil {
		return
	}
	defer ole.CoTaskMemFree(uintptr(unsafe.Pointer(wfx)))

	var bufDur wca.REFERENCE_TIME = 200 * 10000 // 200ms in 100ns-eenheden
	if ac.Initialize(wca.AUDCLNT_SHAREMODE_SHARED, wca.AUDCLNT_STREAMFLAGS_LOOPBACK, bufDur, 0, wfx, nil) != nil {
		return
	}

	var acc *wca.IAudioCaptureClient
	if ac.GetService(wca.IID_IAudioCaptureClient, &acc) != nil {
		return
	}
	defer acc.Release()

	if ac.Start() != nil {
		return
	}
	defer ac.Stop()

	block := int(wfx.NBlockAlign)
	ch := int(wfx.NChannels)
	isFloat := wfx.WBitsPerSample == 32
	if block <= 0 || ch <= 0 {
		return
	}
	tr := NewBeatTracker(float64(wfx.NSamplesPerSec))
	mono := make([]float32, 0, 4096)

	lastCb := time.Now()
	fails := 0
	for {
		if atomic.LoadInt32(&audioProcOn) == 0 {
			return
		}
		if time.Since(lastCb) >= 33*time.Millisecond {
			lastCb = time.Now()
			cb(tr.State())
		}
		// Alle klaarstaande pakketjes leeghalen (WASAPI levert er ~1 per 10 ms);
		// vroeger sliep de lus na elk pakketje en liep hij achter.
		var packet uint32
		if acc.GetNextPacketSize(&packet) != nil {
			fails++
			if fails > 200 {
				return // device weg -> herstart via buitenlus
			}
			time.Sleep(10 * time.Millisecond)
			continue
		}
		fails = 0
		if packet == 0 {
			time.Sleep(4 * time.Millisecond)
			continue
		}
		var data *byte
		var frames, flags uint32
		if acc.GetBuffer(&data, &frames, &flags, nil, nil) != nil {
			time.Sleep(4 * time.Millisecond)
			continue
		}
		mono = mono[:0]
		if frames > 0 && data != nil && flags&wca.AUDCLNT_BUFFERFLAGS_SILENT == 0 {
			buf := unsafe.Slice(data, int(frames)*block)
			bps := block / ch
			for f := 0; f < int(frames); f++ {
				var sum float32
				for c := 0; c < ch; c++ {
					i := f*block + c*bps
					if isFloat {
						sum += math.Float32frombits(uint32(buf[i]) | uint32(buf[i+1])<<8 | uint32(buf[i+2])<<16 | uint32(buf[i+3])<<24)
					} else {
						sum += float32(int16(uint16(buf[i])|uint16(buf[i+1])<<8)) / 32768
					}
				}
				mono = append(mono, sum/float32(ch))
			}
		} else {
			for f := 0; f < int(frames); f++ {
				mono = append(mono, 0)
			}
		}
		acc.ReleaseBuffer(frames)
		if len(mono) > 0 {
			now := time.Now()
			tr.Process(mono, now)
			ringPush(mono, float64(wfx.NSamplesPerSec), now)
		}
	}
}
