package syllafmt

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestProsodyStackEndToEndReference(t *testing.T) {
	ovpk := filepath.Join("..", "邪神ちゃん.ovpk")
	if _, err := os.Stat(ovpk); err != nil {
		t.Skipf("voicebank missing: %v", err)
	}
	metaBytes := readZipMember(t, ovpk, "voices/邪神ちゃん.json")
	var meta struct {
		Network    string            `json:"network"`
		Components map[string]string `json:"components"`
		Entrance   struct {
			Files map[string]string `json:"files"`
		} `json:"entrance"`
	}
	if err := json.Unmarshal(metaBytes, &meta); err != nil {
		t.Fatal(err)
	}
	descRaw, _ := base64.StdEncoding.DecodeString(meta.Entrance.Files["desc"])
	spkID := int(binary.LittleEndian.Uint16(descRaw))
	sbRaw, _ := base64.StdEncoding.DecodeString(meta.Entrance.Files["stylebook.dnni"])
	sb, err := ParseStylebook(sbRaw)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := sb.Get("normal")
	if math.Abs(float64(st.PitchLogitOffset-0.08)) > 1e-5 {
		t.Fatalf("normal PitchLogitOffset=%.6f want 0.08", st.PitchLogitOffset)
	}

	pe, err := ParsePhoneEncoder(readZipMember(t, ovpk, "pe.dnni"))
	if err != nil {
		t.Fatal(err)
	}
	if len(pe.Multi.Phones) != 96 || len(pe.POSTags) != 16 {
		t.Fatalf("unexpected pe sizes: multi=%d pos=%d", len(pe.Multi.Phones), len(pe.POSTags))
	}

	lm, err := ParseLangModel(readZipMember(t, ovpk, "lm.dnni"))
	if err != nil {
		t.Fatal(err)
	}
	cache, err := ParseCharEmbedCache(
		readZipMember(t, ovpk, "components/charembeds/"+meta.Components["charembeds"]+"/desc"),
		readZipMember(t, ovpk, "components/charembeds/"+meta.Components["charembeds"]+"/key"),
		readZipMember(t, ovpk, "components/charembeds/"+meta.Components["charembeds"]+"/data"),
	)
	if err != nil {
		t.Fatal(err)
	}
	lm.AttachCache(cache)
	// Verify _lmce0 matches float32 CharEmbedCache on "みな".
	cached, ok := cache.Lookup("みな")
	if !ok {
		t.Fatal("cache missing みな")
	}
	computed := lm.EncodeCharToken(LMToken{Word: "みな", Special: LMTokWord}, false)
	ceCorr := nhvCorrF32(computed, cached)
	t.Logf("_lmce0 vs charembeds('みな'): corr=%.6f", ceCorr)
	if ceCorr < 0.9998 {
		t.Fatalf("_lmce0 corr too low: %.6f", ceCorr)
	}

	im, err := ParseIntonationModel(readZipMember(t, ovpk, "im.dnni"))
	if err != nil {
		t.Fatal(err)
	}
	a2, err := ParseAcc2IntModel(readZipMember(t, ovpk, "acc2int.dnni"))
	if err != nil {
		t.Fatal(err)
	}

	// Build "こんにちは、みなさん。" strictly from pe.dnni!
	type wordSpec struct {
		tok    LMToken
		pos    string
		phones []string
		acc    []int // 0=_, 1=L, 2=H
	}
	words := []wordSpec{
		{LMToken{Special: LMTokStart}, "補助記号", []string{"sil"}, []int{0}},
		{LMToken{Word: "こんにちは", Special: LMTokWord}, "感動詞",
			[]string{"k", "o", "N", "n", "i", "ch", "i", "w", "a"},
			[]int{0, 1, 2, 0, 2, 0, 2, 0, 2}},
		{LMToken{Word: "、", Special: LMTokWord}, "補助記号", []string{"pau"}, []int{0}},
		{LMToken{Word: "みな", Special: LMTokWord}, "名詞",
			[]string{"m", "i", "n", "a"}, []int{0, 1, 0, 2}},
		{LMToken{Word: "さん", Special: LMTokWord}, "接尾辞",
			[]string{"s", "a", "N"}, []int{0, 1, 1}},
		{LMToken{Word: "。", Special: LMTokWord}, "補助記号", []string{"pau"}, []int{0}},
		{LMToken{Special: LMTokEnd}, "補助記号", []string{"sil"}, []int{0}},
	}
	var toks []LMToken
	var phones []PhoneFeat
	var wordIdx []int
	var dictAcc []int
	for wi, w := range words {
		toks = append(toks, w.tok)
		for pi, r := range w.phones {
			pf, err := pe.BuildJaPhone(r, w.pos, w.acc[pi], pi == 0)
			if err != nil {
				t.Fatal(err)
			}
			phones = append(phones, pf)
			wordIdx = append(wordIdx, wi)
			dictAcc = append(dictAcc, w.acc[pi])
		}
	}

	lmOut := lm.Forward(toks)
	predAcc, imPitch, durFrames, _ := im.Predict(phones, lmOut, lm.OutDim, wordIdx, spkID, st.Vec32)
	pBase := a2.Predict(phones, predAcc, spkID, st.Vec32)
	pUser := a2.Predict(phones, dictAcc, spkID, st.Vec32)
	finalPitch := ApplyPitchResidual(imPitch, pBase, pUser, st.PitchLogitOffset)

	for i := range dictAcc {
		if predAcc[i] != dictAcc[i] {
			t.Errorf("accent[%d]: got %d want %d", i, predAcc[i], dictAcc[i])
		}
	}

	// Leading silence clamp (50 ms = 10 frames).
	durFrames[0] = 10

	// Compare against ref_phones20.json when available.
	var b []byte
	if sc := os.Getenv("VW_SCRATCH"); sc != "" {
		b, _ = os.ReadFile(filepath.Join(sc, "ref_phones20.json"))
	}
	if len(b) > 0 {
		var raw []struct {
			PhoneID  int       `json:"phone_id"`
			Aux22    []float32 `json:"aux22"`
			Pitch    float32   `json:"pitch"`
			HasPitch bool      `json:"has_pitch"`
			Dur      int       `json:"dur"`
		}
		if err := json.Unmarshal(b, &raw); err != nil {
			t.Fatal(err)
		}
		refP := make([]float32, len(raw))
		maxDurDiff := 0
		maxPDiff := 0.0
		for i, rp := range raw {
			if phones[i].PhoneID != rp.PhoneID {
				t.Fatalf("phone[%d] id=%d want %d", i, phones[i].PhoneID, rp.PhoneID)
			}
			if phones[i].HasPitch != rp.HasPitch {
				t.Fatalf("phone[%d] hasPitch=%v want %v", i, phones[i].HasPitch, rp.HasPitch)
			}
			for j := 0; j < 22; j++ {
				if phones[i].Aux22[j] != rp.Aux22[j] {
					t.Fatalf("phone[%d] aux[%d]=%v want %v", i, j, phones[i].Aux22[j], rp.Aux22[j])
				}
			}
			refP[i] = rp.Pitch
			if d := math.Abs(float64(finalPitch[i] - rp.Pitch)); d > maxPDiff {
				maxPDiff = d
			}
			dd := durFrames[i] - rp.Dur
			if dd < 0 {
				dd = -dd
			}
			if dd > maxDurDiff {
				maxDurDiff = dd
			}
		}
		pc := nhvCorrF32(finalPitch, refP)
		t.Logf("Prosody exact pe.dnni match: 20/20 IDs & Aux22; pitch_corr=%.7f max_dp=%.6f max_dur_diff=%d dur=%v",
			pc, maxPDiff, maxDurDiff, durFrames)
		if pc < 0.999 || maxPDiff > 0.005 || maxDurDiff > 1 {
			t.Fatalf("prosody accuracy below threshold")
		}
	}

	if outWav := os.Getenv("VW_FULL_OUT"); outWav != "" {
		for i := range phones {
			phones[i].Pitch = finalPitch[i]
			phones[i].DurFrames = durFrames[i]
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
		mix, _, _ := nhv.Synthesize(voc72, T)
		gain := math.Pow(10.0, float64(st.GainDB)/20.0)
		for i, s := range mix {
			mix[i] = float32(float64(s) * gain)
		}
		if err := os.WriteFile(outWav, WriteWavMono16(mix, nhv.SampleRate), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
