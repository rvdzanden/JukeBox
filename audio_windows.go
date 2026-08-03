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

// startLoopbackEnergy vangt het systeemgeluid ALLEEN op wanneer audioProcOn aanstaat.
func startLoopbackEnergy(cb func(float64)) {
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

func loopbackOnce(cb func(float64)) {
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
	isFloat := wfx.WBitsPerSample == 32
	if block <= 0 {
		return
	}

	env := 0.0
	last := time.Now()
	fails := 0
	for {
		if atomic.LoadInt32(&audioProcOn) == 0 {
			return
		}
		var data *byte
		var frames, flags uint32
		if acc.GetBuffer(&data, &frames, &flags, nil, nil) != nil {
			fails++
			if fails > 200 {
				return // device weg -> herstart via buitenlus
			}
			time.Sleep(15 * time.Millisecond)
			continue
		}
		fails = 0
		var rms float64
		if frames > 0 && data != nil && flags&wca.AUDCLNT_BUFFERFLAGS_SILENT == 0 {
			n := int(frames) * block
			buf := unsafe.Slice(data, n)
			var sum float64
			var cnt int
			if isFloat {
				for i := 0; i+4 <= n; i += 4 {
					v := math.Float32frombits(uint32(buf[i]) | uint32(buf[i+1])<<8 | uint32(buf[i+2])<<16 | uint32(buf[i+3])<<24)
					fv := float64(v)
					sum += fv * fv
					cnt++
				}
			} else {
				for i := 0; i+2 <= n; i += 2 {
					s := int16(uint16(buf[i]) | uint16(buf[i+1])<<8)
					fv := float64(s) / 32768.0
					sum += fv * fv
					cnt++
				}
			}
			if cnt > 0 {
				rms = math.Sqrt(sum / float64(cnt))
			}
		}
		acc.ReleaseBuffer(frames)

		e := rms * 4.0
		if e > 1 {
			e = 1
		}
		if e > env { // snelle aanslag, trage afname
			env = env*0.4 + e*0.6
		} else {
			env = env*0.85 + e*0.15
		}
		if time.Since(last) >= 80*time.Millisecond {
			last = time.Now()
			cb(env)
		}
		time.Sleep(16 * time.Millisecond)
	}
}
