package win

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"laqta/internal/com"
)

// Meter يقيس استهلاك البرنامج (مع عمليات FFmpeg والواجهة) والجهاز.
type Meter struct {
	mu       sync.Mutex
	last     time.Time
	cpu      map[uint32]int64
	sysIdle  int64
	sysTotal int64
	gpu      gpuMeter
}

func ft(f syscall.Filetime) int64 { return int64(f.HighDateTime)<<32 | int64(f.LowDateTime) }

// Detail تفصيل محركات كرت الشاشة، لملف السجل فقط.
func (m *Meter) Detail() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	sort.Strings(m.gpu.detail)
	return strings.Join(m.gpu.detail, " ")
}

func processUsage(pid uint32) (cpu, ram int64) {
	h, err := syscall.OpenProcess(processQueryLimited, false, pid)
	if err != nil {
		return 0, 0
	}
	defer syscall.CloseHandle(h)
	var c, e, k, u syscall.Filetime
	if syscall.GetProcessTimes(h, &c, &e, &k, &u) == nil {
		cpu = ft(k) + ft(u)
	}
	var m struct {
		Size, Faults                           uint32
		PeakWS, WS, a, b, c, d, Pagefile, Peak uintptr
	}
	m.Size = uint32(unsafe.Sizeof(m))
	if r, _, _ := psapi.NewProc("GetProcessMemoryInfo").Call(uintptr(h), uintptr(unsafe.Pointer(&m)), uintptr(m.Size)); r != 0 {
		ram = int64(m.WS)
	}
	return
}

// Trim يرجّع لويندوز الذاكرة اللي البرنامج حجزها وما عاد يلمسها، لو زاد استخدامه عن الحد.
// اللي يحتاجه فعلًا يرجع لحاله فورًا، فما يتأثر التسجيل.
func Trim(pid int, above int64) bool {
	if _, ram := processUsage(uint32(pid)); ram <= above {
		return false
	}
	h, err := syscall.OpenProcess(0x0400|0x0100, false, uint32(pid)) // QUERY_INFORMATION | SET_QUOTA
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	r, _, _ := psapi.NewProc("EmptyWorkingSet").Call(uintptr(h))
	return r != 0
}

func (m *Meter) Sample(pids ...int) Usage {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	u := Usage{AppGPU: -1, GPU: -1, Encoder: -1}
	cur := map[uint32]int64{}
	var used int64
	elapsed := now.Sub(m.last).Seconds() * float64(runtime.NumCPU()) / 100
	for _, p := range append([]int{os.Getpid()}, pids...) {
		if p <= 0 {
			continue
		}
		c, r := processUsage(uint32(p))
		cur[uint32(p)] = c
		u.AppRAM += r
		if old, ok := m.cpu[uint32(p)]; ok && c >= old {
			used += c - old
			u.Split += fmt.Sprintf("pid%d:%.2f%%/%dMB ", p, float64(c-old)/1e7/elapsed, r>>20)
		}
	}
	if el := now.Sub(m.last); !m.last.IsZero() && el > 0 {
		u.AppCPU = float64(used) / 1e7 / el.Seconds() / float64(runtime.NumCPU()) * 100
	}
	m.cpu, m.last = cur, now

	var idle, kern, usr syscall.Filetime
	kernel32.NewProc("GetSystemTimes").Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kern)), uintptr(unsafe.Pointer(&usr)))
	total := ft(kern) + ft(usr)
	if dt := total - m.sysTotal; m.sysTotal > 0 && dt > 0 {
		u.SysCPU = (1 - float64(ft(idle)-m.sysIdle)/float64(dt)) * 100
	}
	m.sysIdle, m.sysTotal = ft(idle), total
	u.AppGPU, u.Encoder, u.GPU = m.gpu.sample(pids)
	return u
}

// gpuMeter نفس عدادات مدير المهام: تشتغل مع كل الكروت وما توقظ كرت الألعاب لو كان نايم.
type gpuMeter struct {
	query, counter uintptr
	failed         bool
	detail         []string
}

var pdh = syscall.NewLazyDLL("pdh.dll")

func (g *gpuMeter) sample(pids []int) (app, enc, all float64) {
	app, enc, all = -1, -1, -1
	if g.failed {
		return
	}
	if g.query == 0 {
		path, _ := syscall.UTF16PtrFromString(`\GPU Engine(*)\Utilization Percentage`)
		r1, _, _ := pdh.NewProc("PdhOpenQueryW").Call(0, 0, uintptr(unsafe.Pointer(&g.query)))
		r2, _, _ := pdh.NewProc("PdhAddEnglishCounterW").Call(g.query, uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&g.counter)))
		if r1 != 0 || r2 != 0 {
			g.failed = true
			return
		}
	}
	pdh.NewProc("PdhCollectQueryData").Call(g.query)
	get := pdh.NewProc("PdhGetFormattedCounterArrayW")
	var size, count uint32
	get.Call(g.counter, 0x200, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), 0)
	if size == 0 {
		return
	}
	type item struct {
		Name   uintptr
		Status uint32
		_      uint32
		Value  float64
	}
	buf := make([]uint64, size/8+1)
	if r, _, _ := get.Call(g.counter, 0x200, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&buf[0]))); r != 0 || count == 0 {
		return
	}
	// الاسم مثل: pid_1234_luid_0x0_0xABCD_phys_0_eng_3_engtype_VideoEncode
	use := map[string]float64{} // كل البرامج، لكل محرك
	own := map[string]float64{} // برنامجنا فقط، لكل محرك
	for _, it := range unsafe.Slice((*item)(unsafe.Pointer(&buf[0])), count) {
		if it.Status > 1 || it.Value <= 0 {
			continue
		}
		name := com.String(it.Name)
		i := strings.Index(name, "_luid_")
		if i < 0 {
			continue
		}
		use[name[i:]] += it.Value
		for _, p := range pids {
			if p > 0 && name[:i] == fmt.Sprintf("pid_%d", p) {
				own[name[i:]] += it.Value
			}
		}
	}
	runtime.KeepAlive(buf)
	g.detail = nil
	all = 0
	for name, v := range use {
		if v >= 1 {
			g.detail = append(g.detail, fmt.Sprintf("%s=%.0f%%", name[len(name)-min(len(name), 40):], v))
		}
		if !strings.Contains(name, "engtype_Video") {
			all = max(all, v)
		}
	}
	app, enc = 0, 0
	for name, v := range own {
		if strings.Contains(name, "engtype_Video") {
			enc = max(enc, v)
		} else {
			app = max(app, v)
		}
	}
	return min(app, 100), min(enc, 100), min(all, 100)
}
