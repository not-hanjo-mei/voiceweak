package syllafmt

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestWavHeader(t *testing.T) {
	samples := make([]float32, 480)
	for i := range samples {
		samples[i] = float32(i%100) / 500
	}
	wav := WriteWavMono16(samples, 48000)
	if len(wav) != 44+480*2 {
		t.Fatalf("len %d", len(wav))
	}
	if !bytes.Equal(wav[36:40], []byte("data")) {
		t.Fatal("data tag")
	}
	if binary.LittleEndian.Uint32(wav[24:]) != 48000 {
		t.Fatal("rate")
	}
	if binary.LittleEndian.Uint32(wav[40:]) != 960 {
		t.Fatal("data len")
	}
	// spot sample: samples[1] = 1/500 → 65
	if binary.LittleEndian.Uint16(wav[46:]) != 65 {
		t.Fatalf("sample1 = %d", binary.LittleEndian.Uint16(wav[46:]))
	}
}
