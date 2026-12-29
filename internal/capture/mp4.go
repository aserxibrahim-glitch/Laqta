package capture

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"

	"laqta/internal/ffmpeg"
)

// تجميع أجزاء fMP4 في ملف MP4 عادي بدون FFmpeg: نقرأ فهرس كل جزء (بضع كيلوبايت)، نبني الفهرس
// الكامل، ثم ننسخ البيانات مرة وحدة. السرعة هي سرعة القرص، وما تتأثر باللعبة اللي شغالة.

var be = binary.BigEndian

var errMP4 = errors.New("mp4: unexpected data")

// boxes يمر على الصناديق داخل b.
func boxes(b []byte, fn func(typ string, body, whole []byte) error) error {
	for len(b) >= 8 {
		n, h := int64(be.Uint32(b)), int64(8)
		if n == 1 && len(b) >= 16 {
			n, h = int64(be.Uint64(b[8:])), 16
		}
		if n < h || n > int64(len(b)) {
			return errMP4
		}
		if err := fn(string(b[4:8]), b[h:n], b[:n]); err != nil {
			return err
		}
		b = b[n:]
	}
	return nil
}

func child(b []byte, path ...string) (body, whole []byte) {
	body = b
	for _, want := range path {
		cur := body
		body, whole = nil, nil
		boxes(cur, func(t string, in, all []byte) error {
			if t == want && whole == nil {
				body, whole = in, all
			}
			return nil
		})
		if whole == nil {
			return nil, nil
		}
	}
	return
}

type mp4Track struct {
	id      uint32
	video   bool
	scale   int64 // وحدات الوقت في الثانية
	edit    int64 // بداية العرض داخل زمن المسار (من elst)
	tkhd    []byte
	mdhd    []byte
	hdlr    []byte
	minf    [][]byte // كل شيء في minf ما عدا stbl
	stsd    []byte
	config  []byte // إعدادات الترميز، للمقارنة بين التشغيلات
	codec   string
	w, h    int
	defDur  uint32
	defSize uint32
	defFlag uint32
}

type mp4Init struct{ tracks []*mp4Track }

func (m *mp4Init) get(video bool) *mp4Track {
	for _, t := range m.tracks {
		if t.video == video {
			return t
		}
	}
	return nil
}

func (m *mp4Init) info() ffmpeg.Info {
	v := m.get(true)
	return ffmpeg.Info{Codec: v.codec, Width: v.w, Height: v.h, HasAudio: m.get(false) != nil}
}

func readInit(path string) (m *mp4Init, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	defer func() { // ملف ناقص أو غريب: نرجع لطريقة FFmpeg بدل ما يطيح البرنامج
		if recover() != nil {
			m, err = nil, errMP4
		}
	}()
	moov, _ := child(b, "moov")
	m = &mp4Init{}
	movie := int64(movieScale)
	if h, _ := child(moov, "mvhd"); h != nil {
		movie = int64(be.Uint32(h[12:]))
		if h[0] == 1 {
			movie = int64(be.Uint32(h[20:]))
		}
	}
	err = boxes(moov, func(typ string, trak, _ []byte) error {
		if typ != "trak" {
			return nil
		}
		t := &mp4Track{}
		_, t.tkhd = child(trak, "tkhd")
		_, t.mdhd = child(trak, "mdia", "mdhd")
		_, t.hdlr = child(trak, "mdia", "hdlr")
		var body []byte
		body, t.stsd = child(trak, "mdia", "minf", "stbl", "stsd")
		if t.tkhd == nil || t.mdhd == nil || t.hdlr == nil || t.stsd == nil {
			return errMP4
		}
		if t.tkhd[8] == 1 {
			t.id = be.Uint32(t.tkhd[28:])
		} else {
			t.id = be.Uint32(t.tkhd[20:])
		}
		if t.mdhd[8] == 1 {
			t.scale = int64(be.Uint32(t.mdhd[28:]))
		} else {
			t.scale = int64(be.Uint32(t.mdhd[20:]))
		}
		switch string(t.hdlr[16:20]) {
		case "vide":
			t.video = true
		case "soun":
		default:
			return nil
		}
		minf, _ := child(trak, "mdia", "minf")
		boxes(minf, func(typ string, _, all []byte) error {
			if typ != "stbl" {
				t.minf = append(t.minf, all)
			}
			return nil
		})
		entry := body[8:]
		four := string(entry[4:8])
		if t.video {
			t.w, t.h = int(be.Uint16(entry[32:])), int(be.Uint16(entry[34:]))
			t.codec = map[string]string{"avc1": "h264", "avc3": "h264", "hvc1": "hevc", "hev1": "hevc", "av01": "av1"}[four]
			for _, c := range []string{"avcC", "hvcC", "av1C"} {
				if in, _ := child(entry[86:], c); in != nil {
					t.config = in
				}
			}
			if t.codec == "" || t.config == nil {
				return errMP4
			}
		} else {
			t.codec, t.config = four, append([]byte(four), entry[24:36]...) // عدد القنوات والتردد
		}
		if e, _ := child(trak, "edts", "elst"); e != nil {
			p, size := e[8:], 12
			if e[0] == 1 {
				size = 20
			}
			for i := 0; i < int(be.Uint32(e[4:])); i++ {
				dur, mt := int64(be.Uint32(p)), int64(int32(be.Uint32(p[4:])))
				if size == 20 {
					dur, mt = int64(be.Uint64(p)), int64(be.Uint64(p[8:]))
				}
				if mt >= 0 {
					t.edit += mt
				} else { // المسار يبدأ متأخر
					t.edit -= dur * t.scale / movie
				}
				p = p[size:]
			}
		}
		m.tracks = append(m.tracks, t)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if m.get(true) == nil || m.get(true).scale <= 0 || len(m.tracks) > 2 {
		return nil, errMP4
	}
	if a := m.get(false); a != nil && a.scale <= 0 {
		return nil, errMP4
	}
	mvex, _ := child(moov, "mvex")
	return m, boxes(mvex, func(typ string, in, _ []byte) error {
		for _, t := range m.tracks {
			if typ == "trex" && t.id == be.Uint32(in[4:]) {
				t.defDur, t.defSize, t.defFlag = be.Uint32(in[12:]), be.Uint32(in[16:]), be.Uint32(in[20:])
			}
		}
		return nil
	})
}

type mp4Sample struct {
	dts  int64
	off  int64
	dur  uint32
	size uint32
	cts  int32
	file int32
	sync bool
}

// readFragments يقرأ فهرس جزء واحد بدون ما يقرأ الفيديو نفسه.
func (m *mp4Init) readFragments(path string, file int32, out map[*mp4Track][]mp4Sample) (err error) {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	defer func() {
		if recover() != nil {
			err = errMP4
		}
	}()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	var head [16]byte
	for pos := int64(0); pos+8 <= st.Size(); {
		if _, err := f.ReadAt(head[:], pos); err != nil && err != io.EOF {
			return err
		}
		n := int64(be.Uint32(head[:]))
		if n == 1 {
			n = int64(be.Uint64(head[8:]))
		}
		if n < 8 || pos+n > st.Size() {
			return errMP4
		}
		if string(head[4:8]) == "moof" {
			b := make([]byte, n)
			if _, err := f.ReadAt(b, pos); err != nil {
				return err
			}
			if err := m.moof(b[8:], pos, st.Size(), file, out); err != nil {
				return err
			}
		}
		pos += n
	}
	return nil
}

func (m *mp4Init) moof(b []byte, start, limit int64, file int32, out map[*mp4Track][]mp4Sample) error {
	return boxes(b, func(typ string, traf, _ []byte) error {
		if typ != "traf" {
			return nil
		}
		var t *mp4Track
		base, dts, next := start, int64(-1), start
		var dDur, dSize, dFlag uint32
		return boxes(traf, func(typ string, p, _ []byte) error {
			if len(p) < 8 {
				return errMP4
			}
			flags := be.Uint32(p) & 0xFFFFFF
			u32 := func(on uint32, into *uint32) {
				if flags&on != 0 {
					*into = be.Uint32(p)
					p = p[4:]
				}
			}
			switch typ {
			case "tfhd":
				id := be.Uint32(p[4:])
				for _, x := range m.tracks {
					if x.id == id {
						t = x
					}
				}
				if t == nil {
					return errMP4
				}
				dDur, dSize, dFlag = t.defDur, t.defSize, t.defFlag
				p = p[8:]
				if flags&1 != 0 {
					base = int64(be.Uint64(p))
					p = p[8:]
				}
				var skip uint32
				u32(2, &skip)
				u32(8, &dDur)
				u32(0x10, &dSize)
				u32(0x20, &dFlag)
			case "tfdt":
				if p[0] == 1 {
					dts = int64(be.Uint64(p[4:]))
				} else {
					dts = int64(be.Uint32(p[4:]))
				}
			case "trun":
				if t == nil || dts < 0 {
					return errMP4
				}
				n := int(be.Uint32(p[4:]))
				p = p[8:]
				off := next
				if flags&1 != 0 {
					off = base + int64(int32(be.Uint32(p)))
					p = p[4:]
				}
				first := dFlag
				u32(4, &first)
				for i := 0; i < n; i++ {
					s := mp4Sample{dts: dts, off: off, file: file}
					dur, size, fl, cts := dDur, dSize, dFlag, uint32(0)
					if i == 0 {
						fl = first
					}
					u32(0x100, &dur)
					u32(0x200, &size)
					u32(0x400, &fl)
					u32(0x800, &cts)
					s.dur, s.size, s.cts, s.sync = dur, size, int32(cts), fl&0x10000 == 0
					off += int64(size)
					dts += int64(dur)
					if off > limit {
						return errMP4
					}
					out[t] = append(out[t], s)
				}
				next = off
			}
			return nil
		})
	})
}

// joinMP4 يكتب كل التشغيلات في ملف واحد جاهز للمشاركة (الفهرس في البداية).
func joinMP4(runs [][]Segment, path string) (info ffmpeg.Info, err error) {
	var first *mp4Init
	var video, audio []mp4Sample
	var files []string
	var clock, audioBase int64 // نهاية المكتوب حتى الآن، بوحدات الفيديو
	for _, run := range runs {
		in, err := readInit(filepath.Join(filepath.Dir(run[0].Path), initName))
		if err != nil {
			return info, err
		}
		if first == nil {
			first = in
		} else if !sameFormat(first, in) {
			return info, errors.New("mp4: runs differ")
		}
		all := map[*mp4Track][]mp4Sample{}
		for _, s := range run {
			if err := in.readFragments(s.Path, int32(len(files)), all); err != nil {
				return info, fmt.Errorf("%s: %w", filepath.Base(s.Path), err)
			}
			files = append(files, s.Path)
		}
		vt, at := in.get(true), in.get(false)
		v := all[vt]
		for len(v) > 0 && !v[0].sync {
			v = v[1:]
		}
		if len(v) == 0 {
			return info, errMP4
		}
		if err := closeGaps(v); err != nil {
			return info, err
		}
		zero, start := float64(v[0].dts+int64(v[0].cts)-vt.edit)/float64(vt.scale), clock
		origin := v[0].dts
		for _, s := range v {
			s.dts += start - origin
			clock = s.dts + int64(s.dur)
			video = append(video, s)
		}
		if at == nil || len(all[at]) == 0 {
			continue
		}
		a := all[at]
		if err := closeGaps(a); err != nil {
			return info, err
		}
		// مكان أول عينة صوت بالنسبة لأول فريم، ثم باقي العينات وراها كما هي.
		shift := int64(math.Round((float64(-at.edit)/float64(at.scale) - zero + float64(start)/float64(vt.scale)) * float64(at.scale)))
		from := start * at.scale / vt.scale
		for len(a) > 0 && a[0].dts+shift+int64(a[0].dur) <= from {
			a = a[1:]
		}
		if len(a) == 0 {
			continue
		}
		for len(audio) > 0 && audio[len(audio)-1].dts >= a[0].dts+shift {
			audio = audio[:len(audio)-1]
		}
		for _, s := range a {
			s.dts += shift
			if s.dts*vt.scale < clock*at.scale {
				audio = append(audio, s)
			}
		}
	}
	if len(video) == 0 {
		return info, errMP4
	}
	vt, at := first.get(true), first.get(false)
	if len(audio) > 0 {
		if err := closeGaps(audio); err != nil {
			return info, err
		}
		audioBase = audio[0].dts
	}
	info = first.info()
	info.HasAudio = len(audio) > 0
	info.Duration = float64(clock) / float64(vt.scale)
	info.FPS = math.Round(float64(len(video))/info.Duration*100) / 100

	tracks := []*outTrack{{t: vt, s: video, edit: int64(video[0].cts)}}
	if len(audio) > 0 {
		o := &outTrack{t: at, s: audio}
		if audioBase < 0 {
			o.edit = -audioBase
		} else {
			o.delay = audioBase
		}
		tracks = append(tracks, o)
	}
	order := layout(tracks)
	var data int64
	for _, c := range order {
		c.out = data
		data += c.bytes
	}
	ftyp := box("ftyp", []byte("isom\x00\x00\x02\x00isomiso2mp41"))
	big := data > 0xF0000000
	size := len(moov(tracks, 0, big))
	mdat := box("mdat")
	if big {
		mdat = append(append([]byte{0, 0, 0, 1}, "mdat"...), u64(uint64(data+16))...)
	} else {
		be.PutUint32(mdat, uint32(data+8))
	}
	head := int64(len(ftyp) + size + len(mdat))

	f, err := os.Create(path)
	if err != nil {
		return info, err
	}
	defer func() {
		if e := f.Close(); err == nil {
			err = e
		}
	}()
	w := bufio.NewWriterSize(f, 4<<20)
	w.Write(ftyp)
	w.Write(moov(tracks, head, big))
	w.Write(mdat)
	if err := copyChunks(w, files, order); err != nil {
		return info, err
	}
	return info, w.Flush()
}

func sameFormat(a, b *mp4Init) bool {
	if len(a.tracks) != len(b.tracks) {
		return false
	}
	for _, v := range []bool{true, false} {
		x, y := a.get(v), b.get(v)
		if (x == nil) != (y == nil) || x != nil && (x.scale != y.scale || x.codec != y.codec || x.w != y.w || x.h != y.h || !bytes.Equal(x.config, y.config)) {
			return false
		}
	}
	return true
}

// closeGaps مدة كل عينة = الفرق بينها وبين اللي بعدها، فما يتراكم أي فرق بين الصوت والصورة.
func closeGaps(s []mp4Sample) error {
	for i := 0; i+1 < len(s); i++ {
		d := s[i+1].dts - s[i].dts
		if d <= 0 || d > math.MaxInt32 {
			return errMP4
		}
		s[i].dur = uint32(d)
	}
	return nil
}

type mp4Chunk struct {
	file       int32
	off, bytes int64
	out        int64
	n          int
}

type outTrack struct {
	t      *mp4Track
	s      []mp4Sample
	edit   int64 // نبدأ العرض من هنا
	delay  int64 // أو نأخر المسار هالقد
	chunks []*mp4Chunk
}

// layout يقسم كل مسار لقطع متصلة، ويرجعها بترتيب الكتابة (الصورة والصوت متداخلين كل ثانية).
func layout(tracks []*outTrack) (order []*mp4Chunk) {
	pos := make([]int, len(tracks))
	for i := range tracks {
		var c *mp4Chunk
		for _, s := range tracks[i].s {
			if c == nil || c.file != s.file || c.off+c.bytes != s.off {
				c = &mp4Chunk{file: s.file, off: s.off}
				tracks[i].chunks = append(tracks[i].chunks, c)
			}
			c.bytes += int64(s.size)
			c.n++
		}
	}
	for {
		var best *mp4Chunk
		at := -1
		for i, t := range tracks {
			if pos[i] < len(t.chunks) {
				if c := t.chunks[pos[i]]; best == nil || c.file < best.file || c.file == best.file && c.off < best.off {
					best, at = c, i
				}
			}
		}
		if best == nil {
			return
		}
		order = append(order, best)
		pos[at]++
	}
}

func copyChunks(w io.Writer, files []string, order []*mp4Chunk) error {
	var f *os.File
	open := int32(-1)
	defer func() {
		if f != nil {
			f.Close()
		}
	}()
	buf := make([]byte, 1<<20)
	for _, c := range order {
		if c.file != open {
			if f != nil {
				f.Close()
			}
			var err error
			if f, err = os.Open(files[c.file]); err != nil {
				return err
			}
			open = c.file
		}
		n, err := io.CopyBuffer(struct{ io.Writer }{w}, struct{ io.Reader }{io.NewSectionReader(f, c.off, c.bytes)}, buf)
		if err != nil {
			return err
		}
		if n != c.bytes {
			return io.ErrUnexpectedEOF
		}
	}
	return nil
}

// ---------- كتابة الفهرس ----------

func box(typ string, parts ...[]byte) []byte {
	n := 8
	for _, p := range parts {
		n += len(p)
	}
	b := append(be.AppendUint32(make([]byte, 0, n), uint32(n)), typ...)
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

func u32s(v ...uint32) (b []byte) {
	for _, x := range v {
		b = be.AppendUint32(b, x)
	}
	return
}

func u64(v uint64) []byte { return be.AppendUint64(nil, v) }

const movieScale = 1000

func moov(tracks []*outTrack, base int64, big bool) []byte {
	var longest int64
	var traks []byte
	for _, o := range tracks {
		last := o.s[len(o.s)-1]
		media := last.dts + int64(last.dur) - o.s[0].dts // مدة المسار بوحداته
		shown := media
		if !o.t.video {
			shown -= o.edit
		}
		ms := (shown*movieScale + o.t.scale/2) / o.t.scale
		delay := o.delay * movieScale / o.t.scale
		longest = max(longest, ms+delay)
		traks = append(traks, o.trak(media, ms, delay, base, big)...)
	}
	matrix := u32s(0x10000, 0, 0, 0, 0x10000, 0, 0, 0, 0x40000000)
	mvhd := box("mvhd", u32s(0, 0, 0, movieScale, uint32(longest), 0x10000), []byte{1, 0}, make([]byte, 10), matrix, make([]byte, 24), u32s(3))
	return box("moov", mvhd, traks)
}

func (o *outTrack) trak(media, ms, delay, base int64, big bool) []byte {
	tkhd := bytes.Clone(o.t.tkhd)
	tkhd[11] |= 3 // مفعّل
	if tkhd[8] == 1 {
		be.PutUint64(tkhd[36:], uint64(ms+delay))
	} else {
		be.PutUint32(tkhd[28:], uint32(ms+delay))
	}
	edits, n := []byte{}, uint32(1)
	if delay > 0 {
		edits, n = u32s(uint32(delay), 0xFFFFFFFF, 0x10000), 2
	}
	edits = append(edits, u32s(uint32(ms), uint32(int32(o.edit)), 0x10000)...)
	edts := box("edts", box("elst", u32s(0, n), edits))
	mdhd := box("mdhd", []byte{1, 0, 0, 0}, make([]byte, 16), u32s(uint32(o.t.scale)), u64(uint64(media)), []byte{0x55, 0xC4, 0, 0})
	minf := bytes.Join(o.t.minf, nil)
	return box("trak", tkhd, edts, box("mdia", mdhd, o.t.hdlr, box("minf", minf, o.stbl(base, big))))
}

func (o *outTrack) stbl(base int64, big bool) []byte {
	var stts, ctts, stss, stsz, stsc, stco []byte
	var nT, nC, nS, nSc uint32
	flushRun := func(dst *[]byte, n *uint32, count, val uint32) {
		if count > 0 {
			*dst = append(*dst, u32s(count, val)...)
			*n++
		}
	}
	var tc, tv, cc uint32
	var cv int32
	hasCts, allSync := false, true
	for i, s := range o.s {
		if s.dur != tv {
			flushRun(&stts, &nT, tc, tv)
			tc, tv = 0, s.dur
		}
		tc++
		if s.cts != cv {
			flushRun(&ctts, &nC, cc, uint32(cv))
			cc, cv = 0, s.cts
		}
		cc++
		hasCts = hasCts || s.cts != 0
		if s.sync {
			stss = be.AppendUint32(stss, uint32(i+1))
			nS++
		} else {
			allSync = false
		}
		stsz = be.AppendUint32(stsz, s.size)
	}
	flushRun(&stts, &nT, tc, tv)
	flushRun(&ctts, &nC, cc, uint32(cv))
	prev := 0
	for i, c := range o.chunks {
		if c.n != prev {
			stsc = append(stsc, u32s(uint32(i+1), uint32(c.n), 1)...)
			nSc++
			prev = c.n
		}
		if big {
			stco = be.AppendUint64(stco, uint64(base+c.out))
		} else {
			stco = be.AppendUint32(stco, uint32(base+c.out))
		}
	}
	parts := [][]byte{o.t.stsd, box("stts", u32s(0, nT), stts)}
	if hasCts {
		parts = append(parts, box("ctts", u32s(1<<24, nC), ctts))
	}
	if o.t.video && !allSync {
		parts = append(parts, box("stss", u32s(0, nS), stss))
	}
	name := "stco"
	if big {
		name = "co64"
	}
	parts = append(parts, box("stsc", u32s(0, nSc), stsc), box("stsz", u32s(0, 0, uint32(len(o.s))), stsz),
		box(name, u32s(0, uint32(len(o.chunks))), stco))
	return box("stbl", parts...)
}
