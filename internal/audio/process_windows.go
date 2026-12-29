package audio

import (
	"context"
	"errors"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"laqta/internal/com"
	"laqta/internal/win"
)

// التقاط صوت برنامج واحد، أو كل الجهاز ما عداه (Process Loopback، ويندوز 10 الحديث و 11).

var (
	iidUnknown    = com.GUID{D: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidAgile      = com.GUID{A: 0x94EA2B94, B: 0xE9CC, C: 0x49E0, D: [8]byte{0xC0, 0xFF, 0xEE, 0x64, 0xCA, 0x8F, 0x5B, 0x90}}
	iidCompletion = com.GUID{A: 0x41D949AB, B: 0x9862, C: 0x444A, D: [8]byte{0x80, 0xF6, 0xC2, 0x61, 0x33, 0x4D, 0xA5, 0xEB}}

	kernel32    = syscall.NewLazyDLL("kernel32.dll")
	createEvent = kernel32.NewProc("CreateEventW")
	setEvent    = kernel32.NewProc("SetEvent")
	activate    = syscall.NewLazyDLL("mmdevapi.dll").NewProc("ActivateAudioInterfaceAsync")
)

// completion كائن COM صغير يناديه ويندوز لما يجهز الصوت.
type completion struct {
	vtable *[4]uintptr
	event  uintptr
}

var (
	vtableOnce sync.Once
	vtable     [4]uintptr
	aliveMu    sync.Mutex
	alive      = map[*completion]bool{} // ويندوز ممكن يلمسها بعد ما نخلص، فما نحررها أبدًا
)

func newCompletion() *completion {
	vtableOnce.Do(func() {
		vtable = [4]uintptr{
			syscall.NewCallback(func(this, riid, out uintptr) uintptr {
				id := *(*com.GUID)(com.Ptr(riid))
				dst := (*uintptr)(com.Ptr(out))
				if id == iidUnknown || id == iidAgile || id == iidCompletion {
					*dst = this
					return 0
				}
				*dst = 0
				return 0x80004002 // E_NOINTERFACE
			}),
			syscall.NewCallback(func(this uintptr) uintptr { return 2 }), // AddRef
			syscall.NewCallback(func(this uintptr) uintptr { return 1 }), // Release
			syscall.NewCallback(func(this, op uintptr) uintptr {
				setEvent.Call((*completion)(com.Ptr(this)).event)
				return 0
			}),
		}
	})
	ev, _, _ := createEvent.Call(0, 0, 0, 0)
	c := &completion{&vtable, ev}
	aliveMu.Lock()
	alive[c] = true
	aliveMu.Unlock()
	return c
}

func openProcess(t Target) (uintptr, error) {
	if err := activate.Find(); err != nil {
		return 0, err
	}
	params := &struct{ Type, PID, Mode uint32 }{Type: 1, PID: t.PID} // PROCESS_LOOPBACK
	if t.Exclude {
		params.Mode = 1
	}
	prop := &struct { // PROPVARIANT من نوع VT_BLOB
		VT   uint16
		_    [6]byte
		Size uint32
		_    uint32
		Data unsafe.Pointer
	}{VT: 65, Size: uint32(unsafe.Sizeof(*params)), Data: unsafe.Pointer(params)}
	path, _ := syscall.UTF16PtrFromString(`VAD\Process_Loopback`)
	done := newCompletion()
	op := new(uintptr)
	hr, _, _ := activate.Call(uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(&iidAudioClient)),
		uintptr(unsafe.Pointer(prop)), uintptr(unsafe.Pointer(done)), uintptr(unsafe.Pointer(op)))
	if com.Failed(hr) {
		return 0, com.Err("ActivateAudioInterfaceAsync", hr)
	}
	defer com.Release(op)
	if r, _ := syscall.WaitForSingleObject(syscall.Handle(done.event), 5000); r != 0 {
		return 0, errors.New("ActivateAudioInterfaceAsync: timeout")
	}
	var result uint32
	var client uintptr
	if hr := com.Call(*op, 3, uintptr(unsafe.Pointer(&result)), uintptr(unsafe.Pointer(&client))); com.Failed(hr) {
		return 0, com.Err("GetActivateResult", hr)
	}
	if com.Failed(uintptr(result)) || client == 0 {
		return 0, com.Err("process loopback", uintptr(result))
	}
	return client, nil
}

// captureProcess يرجع خطأ فقط لو ما اشتغل ولا مرة، يعني ويندوز ما يدعمه.
func captureProcess(ctx context.Context, t Target, dst *Source) error {
	worked := false
	for ctx.Err() == nil {
		if err := captureOnce(ctx, t, dst, &worked); err != nil && !worked {
			return err
		}
		select {
		case <-ctx.Done():
		case <-time.After(500 * time.Millisecond):
		}
	}
	return nil
}

func captureOnce(ctx context.Context, t Target, dst *Source, worked *bool) error {
	client, err := openProcess(t)
	if err != nil {
		return err
	}
	defer com.Release(&client)
	f := waveFormat{Tag: 3, Channels: Channels, Rate: Rate, AvgBytes: Rate * 8, Align: 8, Bits: 32}
	if hr := com.Call(client, 3, 0, flagLoopback|0x00040000, 2000000, 0, uintptr(unsafe.Pointer(&f)), 0); com.Failed(hr) { // EVENTCALLBACK
		return com.Err("Initialize", hr)
	}
	ev, _, _ := createEvent.Call(0, 0, 0, 0)
	defer syscall.CloseHandle(syscall.Handle(ev))
	if hr := com.Call(client, 13, ev); com.Failed(hr) {
		return com.Err("SetEventHandle", hr)
	}
	var capt uintptr
	if hr := com.Call(client, 14, uintptr(unsafe.Pointer(&iidCaptureClient)), uintptr(unsafe.Pointer(&capt))); com.Failed(hr) {
		return com.Err("GetService", hr)
	}
	defer com.Release(&capt)
	if hr := com.Call(client, 10); com.Failed(hr) {
		return com.Err("Start", hr)
	}
	defer com.Call(client, 11)
	*worked = true
	return drain(ctx, capt, dst, func() error { return nil })
}

var voiceApps = map[string]bool{"discord.exe": true, "discordptb.exe": true, "discordcanary.exe": true, "vesktop.exe": true}

// voicePID العملية الأم لديسكورد، وكل عملياته تحتها.
func voicePID() uint32 { return win.RootProcess(voiceApps) }
