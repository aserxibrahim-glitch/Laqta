package events

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

// league يقرأ أحداث المباراة من عميل اللعبة نفسه على الجهاز.
type league struct {
	base string
	http *http.Client
	me   string
	last int // آخر حدث شفناه، -1 = ما قرينا شيء للحين
}

func newLeague(base string) *league {
	// شهادة العميل موقّعة من Riot نفسها ومو من جهة معروفة. الاتصال داخل الجهاز فقط.
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	return &league{base: base, http: &http.Client{Timeout: 800 * time.Millisecond, Transport: tr}, last: -1}
}

func (l *league) close() { l.http.CloseIdleConnections() }

func (l *league) get(ctx context.Context, name string, v any) error {
	r, err := http.NewRequestWithContext(ctx, "GET", l.base+name, nil)
	if err != nil {
		return err
	}
	res, err := l.http.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(v)
}

// بعض الردود فيها الاسم مع الوسم (Name#TAG) وبعضها بدونه.
func plainName(s string) string {
	s, _, _ = strings.Cut(s, "#")
	return strings.ToLower(strings.TrimSpace(s))
}

func (l *league) poll(ctx context.Context) (kills, deaths int) {
	if l.me == "" {
		var name string
		if l.get(ctx, "activeplayername", &name) != nil || name == "" {
			l.last = -1
			return
		}
		l.me = plainName(name)
	}
	var d struct {
		Events []struct {
			EventID                           int
			EventName, KillerName, VictimName string
		}
	}
	if l.get(ctx, "eventdata", &d) != nil {
		l.me, l.last = "", -1 // انتهت المباراة
		return
	}
	top := -1
	for _, e := range d.Events {
		top = max(top, e.EventID)
	}
	if l.last < 0 || top < l.last { // أول قراءة: اللي صار قبل ما نبدأ ما يهمنا
		l.last = max(top, 0)
		return
	}
	for _, e := range d.Events {
		if e.EventID <= l.last || e.EventName != "ChampionKill" {
			continue
		}
		if plainName(e.KillerName) == l.me {
			kills++
		}
		if plainName(e.VictimName) == l.me {
			deaths++
		}
	}
	l.last = top
	return
}
