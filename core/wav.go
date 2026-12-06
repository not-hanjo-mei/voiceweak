package syllafmt

// wav.go — PCM16 mono WAV writer (engine format: 48 kHz, 16-bit, mono —
// freeze-verified via _vocfv1 (48,72,1,48000) + the 60160=47×1280 hop math).

import "encoding/binary"

// WriteWavMono16 packs samples (f32, expected range [-1,1]) into a
// 48 kHz 16-bit mono WAV file image.
func WriteWavMono16(samples []float32, sampleRate int) []byte {
	dataLen := len(samples) * 2
	buf := make([]byte, 44+dataLen)
	copy(buf[0:], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:], uint32(36+dataLen))
	copy(buf[8:], "WAVE")
	copy(buf[12:], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:], 16)
	binary.LittleEndian.PutUint16(buf[20:], 1) // PCM
	binary.LittleEndian.PutUint16(buf[22:], 1) // mono
	binary.LittleEndian.PutUint32(buf[24:], uint32(sampleRate))
	binary.LittleEndian.PutUint32(buf[28:], uint32(sampleRate)*2) // byte rate
	binary.LittleEndian.PutUint16(buf[32:], 2)                    // block align
	binary.LittleEndian.PutUint16(buf[34:], 16)                   // bits
	copy(buf[36:], "data")
	binary.LittleEndian.PutUint32(buf[40:], uint32(dataLen))
	for i, s := range samples {
		v := int16(clampF32(s*32767, -32768, 32767))
		binary.LittleEndian.PutUint16(buf[44+i*2:], uint16(v))
	}
	return buf
}

func clampF32(v float32, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
