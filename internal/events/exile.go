package events

import (
	"bytes"
	"context"
	"io"
	"regexp"

	"laqta/internal/win"
)

// exile يتابع سجل Path of Exile. اللعبة تكتب الموت فقط، وما تكتب القتلات.
type exile struct {
	path string
	pos  int64 // -1 = ما فتحناه للحين
	rest []byte
}

func newExile(path string) *exile { return &exile{path: path, pos: -1} }

func (e *exile) close() {}

// رسائل النظام تبدأ بنقطتين مباشرة بعد القوس، أما كلام اللاعبين فيبدأ باسم صاحبه.
var slain = regexp.MustCompile(`^\S+ \S+ \d+ \S+ \[INFO Client \d+\] : \S+ has been slain\.\s*$`)

func (e *exile) poll(context.Context) (kills, deaths int) {
	f, err := win.OpenShared(e.path)
	if err != nil {
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return
	}
	if e.pos < 0 { // نبدأ من آخر الملف
		e.pos = st.Size()
		return
	}
	if st.Size() < e.pos { // انمسح السجل
		e.pos, e.rest = 0, nil
	}
	b, err := io.ReadAll(io.NewSectionReader(f, e.pos, min(st.Size()-e.pos, 4<<20)))
	if err != nil {
		return
	}
	e.pos += int64(len(b))
	b = append(e.rest, b...)
	for {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			break
		}
		if slain.Match(b[:i]) {
			deaths++
		}
		b = b[i+1:]
	}
	e.rest = append([]byte(nil), b[:min(len(b), 4096)]...)
	return
}
