package app

import (
	"encoding/binary"
	"math"
)

// makeDing نغمة قصيرة هادئة صاعدة لتأكيد الحفظ.
func makeDing() []byte { return tones(880, 1318.5) }

// makeBuzz نغمة نازلة: ما انحفظ.
func makeBuzz() []byte { return tones(330, 220) }

// tones نغمتين ورا بعض (WAV).
func tones(first, second float64) []byte {
	const rate = 44100
	n := rate * 28 / 100
	data := make([]byte, 0, n*2)
	for i := 0; i < n; i++ {
		t := float64(i) / rate
		v := math.Sin(2*math.Pi*first*t) * math.Exp(-t*16)
		if t > 0.09 {
			v += math.Sin(2*math.Pi*second*(t-0.09)) * math.Exp(-(t-0.09)*16)
		}
		v *= math.Min(t/0.004, 1) * 0.16
		data = binary.LittleEndian.AppendUint16(data, uint16(int16(v*32767)))
	}
	le := binary.LittleEndian
	h := append([]byte("RIFF"), le.AppendUint32(nil, uint32(36+len(data)))...)
	h = append(h, "WAVEfmt "...)
	h = le.AppendUint32(h, 16)
	h = le.AppendUint16(h, 1)
	h = le.AppendUint16(h, 1)
	h = le.AppendUint32(h, rate)
	h = le.AppendUint32(h, rate*2)
	h = le.AppendUint16(h, 2)
	h = le.AppendUint16(h, 16)
	h = append(h, "data"...)
	h = le.AppendUint32(h, uint32(len(data)))
	return append(h, data...)
}
