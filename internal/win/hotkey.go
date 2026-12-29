package win

import (
	"laqta/internal/lang"

	"errors"
	"strconv"
	"strings"
)

const (
	modAlt      = 1
	modCtrl     = 2
	modShift    = 4
	modWin      = 8
	modNoRepeat = 0x4000
)

var namedKeys = map[string]uint32{
	"SPACE": 0x20, "PAGEUP": 0x21, "PAGEDOWN": 0x22, "END": 0x23, "HOME": 0x24,
	"LEFT": 0x25, "UP": 0x26, "RIGHT": 0x27, "DOWN": 0x28, "PRINTSCREEN": 0x2C,
	"INSERT": 0x2D, "DELETE": 0x2E, "PAUSE": 0x13, "SCROLLLOCK": 0x91, "TAB": 0x09,
	"NUMPADMULTIPLY": 0x6A, "NUMPADADD": 0x6B, "NUMPADSUBTRACT": 0x6D,
	"NUMPADDECIMAL": 0x6E, "NUMPADDIVIDE": 0x6F,
	"BACKQUOTE": 0xC0, "MINUS": 0xBD, "EQUAL": 0xBB, "BRACKETLEFT": 0xDB, "BRACKETRIGHT": 0xDD,
	"BACKSLASH": 0xDC, "SEMICOLON": 0xBA, "QUOTE": 0xDE, "COMMA": 0xBC, "PERIOD": 0xBE, "SLASH": 0xBF,
}

// ParseHotkey يحوّل "Alt+F8" إلى أرقام ويندوز.
func ParseHotkey(s string) (mods, vk uint32, err error) {
	for _, part := range strings.Split(s, "+") {
		p := strings.ToUpper(strings.TrimSpace(part))
		switch p {
		case "ALT":
			mods |= modAlt
			continue
		case "CTRL", "CONTROL":
			mods |= modCtrl
			continue
		case "SHIFT":
			mods |= modShift
			continue
		case "WIN", "META":
			mods |= modWin
			continue
		}
		if vk != 0 || p == "" {
			return 0, 0, errors.New("اختصار غير صحيح")
		}
		switch {
		case len(p) == 1 && (p[0] >= 'A' && p[0] <= 'Z' || p[0] >= '0' && p[0] <= '9'):
			vk = uint32(p[0])
		case p[0] == 'F' && len(p) <= 3:
			if n, e := strconv.Atoi(p[1:]); e == nil && n >= 1 && n <= 24 {
				vk = uint32(0x6F + n)
			}
		case strings.HasPrefix(p, "NUMPAD") && len(p) == 7 && p[6] >= '0' && p[6] <= '9':
			vk = uint32(0x60 + int(p[6]-'0'))
		}
		if vk == 0 {
			vk = namedKeys[p]
		}
		if vk == 0 {
			return 0, 0, errors.New(lang.T("زر غير مدعوم: ") + part)
		}
	}
	if vk == 0 {
		return 0, 0, errors.New("الاختصار ناقص، أضف زر")
	}
	// زر عادي لوحده بدون Ctrl/Alt راح يعطّل الكتابة في كل الجهاز.
	isF := vk >= 0x70 && vk <= 0x87
	safeAlone := isF || vk == 0x2C || vk == 0x13 || vk == 0x91 || vk == 0x2D || (vk >= 0x60 && vk <= 0x6F)
	if mods&(modAlt|modCtrl|modWin) == 0 && !safeAlone {
		return 0, 0, errors.New("أضف Ctrl أو Alt مع الزر")
	}
	return mods, vk, nil
}
