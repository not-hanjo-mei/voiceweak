package syllafmt

import (
	"archive/zip"
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func readZipMember(t *testing.T, zipPath, suffix string) []byte {
	t.Helper()
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Skipf("archive %s not present: %v", zipPath, err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, suffix) {
			rc, err := f.Open()
			if err != nil {
				t.Fatalf("open %s: %v", f.Name, err)
			}
			defer rc.Close()
			b, err := io.ReadAll(rc)
			if err != nil {
				t.Fatalf("read %s: %v", f.Name, err)
			}
			return b
		}
	}
	t.Fatalf("%s not found in %s", suffix, zipPath)
	return nil
}

func TestParseDnniTreeAllV1(t *testing.T) {
	ovpk := filepath.Join("..", "邪神ちゃん.ovpk")
	zr, err := zip.OpenReader(ovpk)
	if err != nil {
		t.Skipf("voicebank missing: %v", err)
	}
	defer zr.Close()
	wantRoots := map[string]string{
		"im.dnni":      "_imprd1",
		"acc2int.dnni": "_ac2in1",
		"pe.dnni":      "_phenc1",
		"am.dnni":      "_ttscs1",
		"lm.dnni":      "_lmbrt1",
		"vocoder.dnni": "_nhvpl3",
	}
	seen := 0
	for _, f := range zr.File {
		bn := filepath.Base(f.Name)
		want, ok := wantRoots[bn]
		if !ok {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		root, err := ParseDnniTree(b)
		if err != nil {
			t.Fatalf("%s: ParseDnniTree failed: %v", bn, err)
		}
		if root.Tag != want {
			t.Fatalf("%s: root=%q want %q", bn, root.Tag, want)
		}
		seen++
	}
	if seen != len(wantRoots) {
		t.Fatalf("parsed %d dnni files, want %d", seen, len(wantRoots))
	}
}

func TestNHVParseBothVoicebanks(t *testing.T) {
	for _, ovpk := range []string{"邪神ちゃん.ovpk", "重音テト.ovpk"} {
		b := readZipMember(t, filepath.Join("..", ovpk), "vocoder.dnni")
		v, err := ParseNHV(b)
		if err != nil {
			t.Fatalf("%s: ParseNHV: %v", ovpk, err)
		}
		if v.SampleRate != 48000 || v.Hop != 240 || v.FeatDim != 72 || v.NBands != 8 {
			t.Fatalf("%s: unexpected params sr=%d hop=%d dim=%d bands=%d", ovpk, v.SampleRate, v.Hop, v.FeatDim, v.NBands)
		}
	}
}

func TestNHVSynthesizeExactReference(t *testing.T) {
	sc := os.Getenv("VW_SCRATCH")
	if sc == "" {
		t.Skip("VW_SCRATCH not set; skipping local reference test")
	}
	inPath := filepath.Join(sc, "ref_voc_in.json")
	refWavPath := filepath.Join(sc, "ref_utt2.wav")
	rawJSON, err := os.ReadFile(inPath)
	if err != nil {
		t.Skipf("scratch reference %s not present: %v", inPath, err)
	}
	var batches []struct {
		Frames [][]float32 `json:"frames"`
	}
	if err := json.Unmarshal(rawJSON, &batches); err != nil {
		t.Fatal(err)
	}
	var flat []float32
	T := 0
	for _, b := range batches {
		for _, fr := range b.Frames {
			flat = append(flat, fr...)
			T++
		}
	}

	vocBytes := readZipMember(t, filepath.Join("..", "邪神ちゃん.ovpk"), "vocoder.dnni")
	nhv, err := ParseNHV(vocBytes)
	if err != nil {
		t.Fatal(err)
	}
	mix, harm, noise := nhv.Synthesize(flat, T)
	if len(mix) != T*240 {
		t.Fatalf("len(mix)=%d want %d", len(mix), T*240)
	}
	// Apply engine's -1.0 dB master gain.
	scaled := make([]float32, len(mix))
	for i, s := range mix {
		scaled[i] = float32(float64(s) * NHVDefaultGain)
	}

	// Optional dump for listening test.
	if outWav := os.Getenv("VW_NHV_OUT"); outWav != "" {
		if err := os.WriteFile(outWav, WriteWavMono16(scaled, nhv.SampleRate), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	wavBytes, err := os.ReadFile(refWavPath)
	if err != nil {
		t.Skipf("ref wav missing: %v", err)
	}
	ref := decodeWAV16Data(wavBytes)
	n := len(scaled)
	if len(ref) < n {
		n = len(ref)
	}
	fullCorr := nhvCorrF32(scaled[:n], ref[:n])
	harmCorr := nhvCorrF32(harm[:n], ref[:n])
	var corrs []float64
	above99 := 0
	for i := 0; i < T; i++ {
		if flat[i*72] < 0.5 {
			continue
		}
		a := scaled[i*240 : (i+1)*240]
		b := ref[i*240 : (i+1)*240]
		if rmsF32(b) <= 0.01 {
			continue
		}
		c := nhvCorrF32(a, b)
		corrs = append(corrs, c)
		if c >= 0.99 {
			above99++
		}
	}
	sort.Float64s(corrs)
	med := corrs[len(corrs)/2]
	t.Logf("T=%d full_corr=%.6f harm_corr=%.6f noise_rms=%.5f voiced=%d median=%.6f >=0.99: %d/%d",
		T, fullCorr, harmCorr, rmsF32(noise), len(corrs), med, above99, len(corrs))
	if fullCorr < 0.985 {
		t.Fatalf("full_corr %.6f < 0.985", fullCorr)
	}
	if med < 0.995 {
		t.Fatalf("voiced median TD corr %.6f < 0.995", med)
	}
}

func decodeWAV16Data(b []byte) []float32 {
	// Find "data" chunk.
	pos := 12
	for pos+8 <= len(b) {
		id := string(b[pos : pos+4])
		sz := int(binary.LittleEndian.Uint32(b[pos+4 : pos+8]))
		pos += 8
		if id == "data" {
			if pos+sz > len(b) {
				sz = len(b) - pos
			}
			n := sz / 2
			out := make([]float32, n)
			for i := 0; i < n; i++ {
				out[i] = float32(int16(binary.LittleEndian.Uint16(b[pos+i*2:]))) / 32768.0
			}
			return out
		}
		pos += sz
	}
	return nil
}

func nhvCorrF32(a, b []float32) float64 {
	var sa, sb float64
	for i := range a {
		sa += float64(a[i])
		sb += float64(b[i])
	}
	ma := sa / float64(len(a))
	mb := sb / float64(len(b))
	var num, da, db float64
	for i := range a {
		xa := float64(a[i]) - ma
		xb := float64(b[i]) - mb
		num += xa * xb
		da += xa * xa
		db += xb * xb
	}
	if da == 0 || db == 0 {
		return 0
	}
	return num / math.Sqrt(da*db)
}

func rmsF32(a []float32) float64 {
	var s float64
	for _, v := range a {
		s += float64(v) * float64(v)
	}
	return math.Sqrt(s / float64(len(a)))
}
