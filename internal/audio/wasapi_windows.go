package audio

import (
	"context"
	"errors"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"laqta/internal/com"
	"laqta/internal/lang"
)

var (
	clsidEnumerator  = com.GUID{A: 0xBCDE0395, B: 0xE52F, C: 0x467C, D: [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidEnumerator    = com.GUID{A: 0xA95664D2, B: 0x9614, C: 0x4F35, D: [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidAudioClient   = com.GUID{A: 0x1CB9AD4C, B: 0xDBFA, C: 0x4C32, D: [8]byte{0xB1, 0x78, 0xC2, 0xF5, 0x68, 0xA7, 0x03, 0xB2}}
	iidCaptureClient = com.GUID{A: 0xC8ADBD64, B: 0xE71E, C: 0x48A0, D: [8]byte{0xA4, 0xDE, 0x18, 0x5C, 0x39, 0x5C, 0xD3, 0x17}}
	keyFriendlyName  = struct {
		G   com.GUID
		PID uint32
	}{com.GUID{A: 0xA45C254E, B: 0xDF1C, C: 0x4EFD, D: [8]byte{0x80, 0x20, 0x67, 0xD1, 0x46, 0xA8, 0x50, 0xE0}}, 14}
)

const (
	flowRender, flowCapture = 0, 1
	flagLoopback            = 0x00020000
	flagAutoConvert         = 0x80000000 | 0x08000000 // ويندوز يحوّل أي صيغة إلى 48kHz ستيريو
)

type waveFormat struct {
	Tag, Channels  uint16
	Rate, AvgBytes uint32
	Align, Bits    uint16
	Extra          uint16
}

// Capture يلتقط من الجهاز الافتراضي (أو المختار) ويعيد المحاولة تلقائيًا لو تغيّرت السماعة.
// ما يرجع خطأ إلا مع برنامج واحد (PID)، لو ويندوز ما يدعم فصل الصوت.
func Capture(ctx context.Context, t Target, dst *Source) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	com.Init(com.MTA)
	defer com.Uninit()
	if t.PID != 0 {
		return captureProcess(ctx, t, dst)
	}
	for ctx.Err() == nil {
		capture(ctx, !t.Mic, t.Device, dst)
		select {
		case <-ctx.Done():
		case <-time.After(500 * time.Millisecond):
		}
	}
	return nil
}

func openDevice(enum uintptr, loopback bool, id string) (uintptr, error) {
	var dev uintptr
	if id != "" {
		p, err := syscall.UTF16PtrFromString(id)
		if err != nil {
			return 0, err
		}
		if !com.Failed(com.Call(enum, 5, uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&dev)))) && dev != 0 {
			var state uint32
			com.Call(dev, 6, uintptr(unsafe.Pointer(&state)))
			if state == 1 {
				return dev, nil
			}
			com.Release(&dev) // المايك المختار مفصول، نستخدم الافتراضي
		}
	}
	flow := uintptr(flowCapture)
	if loopback {
		flow = flowRender
	}
	if hr := com.Call(enum, 4, flow, 0, uintptr(unsafe.Pointer(&dev))); com.Failed(hr) || dev == 0 {
		return 0, com.Err("GetDefaultAudioEndpoint", hr)
	}
	return dev, nil
}

func deviceIDOf(dev uintptr) string {
	var p uintptr
	com.Call(dev, 5, uintptr(unsafe.Pointer(&p)))
	return com.TakeString(p)
}

func capture(ctx context.Context, loopback bool, deviceID string, dst *Source) error {
	enum, err := com.Create(&clsidEnumerator, &iidEnumerator)
	if err != nil {
		return err
	}
	defer com.Release(&enum)
	dev, err := openDevice(enum, loopback, deviceID)
	if err != nil {
		return err
	}
	defer com.Release(&dev)
	current := deviceIDOf(dev)

	var client, capt uintptr
	if hr := com.Call(dev, 3, uintptr(unsafe.Pointer(&iidAudioClient)), 23, 0, uintptr(unsafe.Pointer(&client))); com.Failed(hr) {
		return com.Err("Activate", hr)
	}
	defer com.Release(&client)
	f := waveFormat{Tag: 3, Channels: Channels, Rate: Rate, AvgBytes: Rate * 8, Align: 8, Bits: 32}
	flags := uintptr(flagAutoConvert)
	if loopback {
		flags |= flagLoopback
	}
	if hr := com.Call(client, 3, 0, flags, 2000000, 0, uintptr(unsafe.Pointer(&f)), 0); com.Failed(hr) { // 200ms
		return com.Err("Initialize", hr)
	}
	if hr := com.Call(client, 14, uintptr(unsafe.Pointer(&iidCaptureClient)), uintptr(unsafe.Pointer(&capt))); com.Failed(hr) {
		return com.Err("GetService", hr)
	}
	defer com.Release(&capt)
	if hr := com.Call(client, 10); com.Failed(hr) {
		return com.Err("Start", hr)
	}
	defer com.Call(client, 11)

	// لو المستخدم غيّر السماعة أو المايك الافتراضي ننتقل له.
	return drain(ctx, capt, dst, func() error {
		if d, err := openDevice(enum, loopback, deviceID); err == nil {
			id := deviceIDOf(d)
			com.Release(&d)
			if id != current {
				return errors.New("device changed")
			}
		}
		return nil
	})
}

// drain ينقل العينات من ويندوز إلى المصدر، وكل ثانيتين يستدعي check.
func drain(ctx context.Context, capt uintptr, dst *Source, check func() error) error {
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	lastCheck := time.Now()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		now := time.Now()
		for {
			var next uint32
			if hr := com.Call(capt, 5, uintptr(unsafe.Pointer(&next))); com.Failed(hr) {
				return com.Err("GetNextPacketSize", hr) // غالبًا انفصل الجهاز
			}
			if next == 0 {
				break
			}
			var data uintptr
			var frames, fl uint32
			if hr := com.Call(capt, 3, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&frames)), uintptr(unsafe.Pointer(&fl)), 0, 0); com.Failed(hr) {
				return com.Err("GetBuffer", hr)
			}
			if frames > 0 {
				buf := make([]float32, frames*Channels)
				if fl&2 == 0 && data != 0 { // 2 = صمت
					copy(buf, unsafe.Slice((*float32)(com.Ptr(data)), int(frames)*Channels))
				}
				dst.Push(now, buf)
			}
			com.Call(capt, 4, uintptr(frames))
		}
		if now.Sub(lastCheck) > 2*time.Second {
			lastCheck = now
			if err := check(); err != nil {
				return err
			}
		}
	}
}

// Microphones قائمة المايكات المتصلة.
func Microphones() []Device {
	ch := make(chan []Device, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		com.Init(com.MTA)
		defer com.Uninit()
		ch <- microphones()
	}()
	return <-ch
}

func microphones() (list []Device) {
	enum, err := com.Create(&clsidEnumerator, &iidEnumerator)
	if err != nil {
		return nil
	}
	defer com.Release(&enum)
	var coll uintptr
	if com.Failed(com.Call(enum, 3, flowCapture, 1, uintptr(unsafe.Pointer(&coll)))) {
		return nil
	}
	defer com.Release(&coll)
	var n uint32
	com.Call(coll, 3, uintptr(unsafe.Pointer(&n)))
	for i := uint32(0); i < n; i++ {
		var dev, store uintptr
		if com.Failed(com.Call(coll, 4, uintptr(i), uintptr(unsafe.Pointer(&dev)))) {
			continue
		}
		d := Device{ID: deviceIDOf(dev)}
		if !com.Failed(com.Call(dev, 4, 0, uintptr(unsafe.Pointer(&store)))) {
			var pv struct {
				VT  uint16
				_   [6]byte
				Ptr uintptr
				_   uintptr
			}
			com.Call(store, 5, uintptr(unsafe.Pointer(&keyFriendlyName)), uintptr(unsafe.Pointer(&pv)))
			if pv.VT == 31 {
				d.Name = com.TakeString(pv.Ptr)
			}
			com.Release(&store)
		}
		com.Release(&dev)
		if d.Name == "" {
			d.Name = lang.T("مايك ") + string(rune('1'+i))
		}
		list = append(list, d)
	}
	return list
}
