// Package lang ترجمة نصوص البرنامج. النص العربي هو المفتاح، وأي نص ما له ترجمة يرجع مثل ما هو.
package lang

import "sync/atomic"

const (
	Arabic  = "ar"
	English = "en"
)

var english atomic.Bool

func Set(l string) { english.Store(l == English) }

// RTL هل اللغة الحالية من اليمين لليسار.
func RTL() bool { return !english.Load() }

func T(s string) string {
	if english.Load() {
		if e, ok := en[s]; ok {
			return e
		}
	}
	return s
}
