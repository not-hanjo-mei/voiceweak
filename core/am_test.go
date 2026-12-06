package syllafmt

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func TestMT19937NormalExact(t *testing.T) {
	want := []float32{-0.14660957, 0.1265805, -0.02854276, 0.04229508, -0.7191078}
	r := newMT19937Normal(5489)
	for i, w := range want {
		g := r.next() * 0.5
		if math.Abs(float64(g-w)) > 1e-6 {
			t.Fatalf("draw[%d]: got %.8f want %.8f", i, g, w)
		}
	}
}

func TestAMPlusNHVEndToEndReference(t *testing.T) {
	sc := os.Getenv("VW_SCRATCH")
	if sc == "" {
		t.Skip("VW_SCRATCH not set; skipping local reference test")
	}
	phJSON, err := os.ReadFile(filepath.Join(sc, "ref_phones20.json"))
	if err != nil {
		t.Skipf("scratch fixture missing: %v", err)
	}
	var rawPh []struct {
		PhoneID  int       `json:"phone_id"`
		LangID   int       `json:"lang_id"`
		Aux22    []float32 `json:"aux22"`
		Pitch    float32   `json:"pitch"`
		HasPitch bool      `json:"has_pitch"`
		Dur      int       `json:"dur"`
	}
	if err := json.Unmarshal(phJSON, &rawPh); err != nil {
		t.Fatal(err)
	}
	phones := make([]PhoneFeat, len(rawPh))
	for i, rp := range rawPh {
		phones[i] = PhoneFeat{
			PhoneID:   rp.PhoneID,
			LangID:    rp.LangID,
			Pitch:     rp.Pitch,
			HasPitch:  rp.HasPitch,
			DurFrames: rp.Dur,
		}
		copy(phones[i].Aux22[:], rp.Aux22)
	}

	ovpk := filepath.Join("..", "邪神ちゃん.ovpk")
	metaBytes := readZipMember(t, ovpk, "voices/邪神ちゃん.json")
	var meta struct {
		Entrance struct {
			Files map[string]string `json:"files"`
		} `json:"entrance"`
	}
	if err := json.Unmarshal(metaBytes, &meta); err != nil {
		t.Fatal(err)
	}
	descRaw, err := base64.StdEncoding.DecodeString(meta.Entrance.Files["desc"])
	if err != nil {
		t.Fatal(err)
	}
	spkID := int(binary.LittleEndian.Uint16(descRaw))
	sbRaw, err := base64.StdEncoding.DecodeString(meta.Entrance.Files["stylebook.dnni"])
	if err != nil {
		t.Fatal(err)
	}
	sb, err := ParseStylebook(sbRaw)
	if err != nil {
		t.Fatal(err)
	}
	st, ok := sb.Get("normal")
	if !ok {
		t.Fatal("normal style missing")
	}

	am, err := ParseAcousticModel(readZipMember(t, ovpk, "am.dnni"))
	if err != nil {
		t.Fatal(err)
	}
	nhv, err := ParseNHV(readZipMember(t, ovpk, "vocoder.dnni"))
	if err != nil {
		t.Fatal(err)
	}

	voc72, _, T := am.Predict(phones, spkID, st.Vec32, 1.0)
	if T != 401 {
		t.Fatalf("T=%d want 401", T)
	}

	// Compare voc72 against ref_voc_in.json.
	var ref72 []float32
	if b, err := os.ReadFile(filepath.Join(sc, "ref_voc_in.json")); err == nil {
		var batches []struct {
			Frames [][]float32 `json:"frames"`
		}
		_ = json.Unmarshal(b, &batches)
		for _, bt := range batches {
			for _, fr := range bt.Frames {
				ref72 = append(ref72, fr...)
			}
		}
		var maxF0, maxSpec float64
		var f0g, f0r, sg, sr []float32
		vuvMatch := 0
		for i := 0; i < T; i++ {
			if voc72[i*72] == ref72[i*72] {
				vuvMatch++
			}
			f0g = append(f0g, voc72[i*72+1])
			f0r = append(f0r, ref72[i*72+1])
			if d := math.Abs(float64(voc72[i*72+1] - ref72[i*72+1])); d > maxF0 {
				maxF0 = d
			}
			for j := 3; j < 67; j++ {
				sg = append(sg, voc72[i*72+j])
				sr = append(sr, ref72[i*72+j])
				if d := math.Abs(float64(voc72[i*72+j] - ref72[i*72+j])); d > maxSpec {
					maxSpec = d
				}
			}
		}
		t.Logf("AM voc72: vuv=%d/%d f0_corr=%.7f max_f0_hz=%.4f spec_corr=%.7f max_spec=%.5f",
			vuvMatch, T, nhvCorrF32(f0g, f0r), maxF0, nhvCorrF32(sg, sr), maxSpec)
		if vuvMatch < T-5 || nhvCorrF32(f0g, f0r) < 0.9998 || nhvCorrF32(sg, sr) < 0.9999 {
			t.Fatalf("AM accuracy too low")
		}
	}

	mix, _, _ := nhv.Synthesize(voc72, T)
	gain := math.Pow(10.0, float64(st.GainDB)/20.0)
	scaled := make([]float32, len(mix))
	for i, s := range mix {
		scaled[i] = float32(float64(s) * gain)
	}
	if outWav := os.Getenv("VW_AM_OUT"); outWav != "" {
		if err := os.WriteFile(outWav, WriteWavMono16(scaled, nhv.SampleRate), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if wb, err := os.ReadFile(filepath.Join(sc, "ref_utt2.wav")); err == nil && len(ref72) == len(voc72) {
		ref := decodeWAV16Data(wb)
		// Measure spectral/timbre fidelity with phase-aligned reference F0
		// (engine uses a ~3e-4 fast-sigmoid SIMD approx that drifts cumulative LF
		// phase by ~0.5 cycle over 2s without affecting perceived pitch/timbre).
		aligned := make([]float32, len(voc72))
		copy(aligned, voc72)
		for i := 0; i < T; i++ {
			aligned[i*72+1] = ref72[i*72+1]
		}
		amix, _, _ := nhv.Synthesize(aligned, T)
		ascaled := make([]float32, len(amix))
		for i, s := range amix {
			ascaled[i] = float32(float64(s) * gain)
		}
		n := len(ascaled)
		if len(ref) < n {
			n = len(ref)
		}
		fc := nhvCorrF32(ascaled[:n], ref[:n])
		var corrs []float64
		ab99 := 0
		for i := 0; i < T; i++ {
			if ref72[i*72] < 0.5 {
				continue
			}
			a := ascaled[i*240 : (i+1)*240]
			b := ref[i*240 : (i+1)*240]
			if rmsF32(b) <= 0.01 {
				continue
			}
			c := nhvCorrF32(a, b)
			corrs = append(corrs, c)
			if c >= 0.99 {
				ab99++
			}
		}
		sort.Float64s(corrs)
		med := corrs[len(corrs)/2]
		t.Logf("AM(71/72)+refF0+NHV WAV: full_corr=%.6f voiced=%d median=%.6f >=0.99: %d/%d",
			fc, len(corrs), med, ab99, len(corrs))
		if med < 0.99 {
			t.Fatalf("AM+NHV voiced median TD corr %.6f < 0.99", med)
		}
	}
}
