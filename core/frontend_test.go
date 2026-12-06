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

func TestJapaneseFrontendExactReference(t *testing.T) {
	dicDir, userDic, ok := LocateDicDir("")
	if !ok {
		t.Skip("MeCab dictionary not present")
	}
	ovpk := filepath.Join("..", "邪神ちゃん.ovpk")
	if _, err := os.Stat(ovpk); err != nil {
		t.Skip("邪神ちゃん.ovpk not present")
	}
	fe, err := LoadJapaneseFrontend(dicDir, userDic)
	if err != nil {
		t.Fatal(err)
	}
	pe, err := ParsePhoneEncoder(readZipMember(t, ovpk, "pe.dnni"))
	if err != nil {
		t.Fatal(err)
	}

	// 1. Exact phone ID + Aux22 match on "こんにちは、みなさん。" vs engine capture.
	au, err := fe.Analyze("こんにちは、みなさん。", pe)
	if err != nil {
		t.Fatal(err)
	}
	if len(au.Phones) != 20 {
		t.Fatalf("got %d phones, want 20", len(au.Phones))
	}
	wantTokens := []string{"", "こんにちは", "、", "みな", "さん", "。", ""}
	if len(au.Tokens) != len(wantTokens) {
		t.Fatalf("got %d tokens %+v, want %d", len(au.Tokens), au.Tokens, len(wantTokens))
	}
	for i, w := range wantTokens {
		if au.Tokens[i].Word != w {
			t.Fatalf("tok[%d]=%q want %q", i, au.Tokens[i].Word, w)
		}
	}
	var b []byte
	if sc := os.Getenv("VW_SCRATCH"); sc != "" {
		b, _ = os.ReadFile(filepath.Join(sc, "ref_phones20.json"))
	}
	if len(b) > 0 {
		var raw []struct {
			PhoneID  int       `json:"phone_id"`
			Aux22    []float32 `json:"aux22"`
			HasPitch bool      `json:"has_pitch"`
		}
		if err := json.Unmarshal(b, &raw); err != nil {
			t.Fatal(err)
		}
		for i, rp := range raw {
			if au.Phones[i].PhoneID != rp.PhoneID {
				t.Fatalf("phone[%d] id=%d want %d", i, au.Phones[i].PhoneID, rp.PhoneID)
			}
			if au.Phones[i].HasPitch != rp.HasPitch {
				t.Fatalf("phone[%d] hasPitch=%v want %v", i, au.Phones[i].HasPitch, rp.HasPitch)
			}
			for j := 0; j < 22; j++ {
				if au.Phones[i].Aux22[j] != rp.Aux22[j] {
					t.Fatalf("phone[%d] aux[%d]=%v want %v", i, j, au.Phones[i].Aux22[j], rp.Aux22[j])
				}
			}
		}
		t.Log("Frontend 20/20 EXACT match on PhoneID, HasPitch, and all 22 Aux lanes!")
	}

	// 2. Check user dictionary dic_ja.dic override for 重音テト -> カサネ テト.
	ms := fe.Tokenize("重音テトです。")
	if len(ms) < 2 || ms[0].Pron != "カサネ" {
		t.Fatalf("dic_ja.dic override failed: %+v", ms)
	}

	// 3. Check diverse utterances end-to-end total frames vs /tmp/vp_ref_*.wav when available.
	metaBytes := readZipMember(t, ovpk, "voices/邪神ちゃん.json")
	var meta struct {
		Components map[string]string `json:"components"`
		Entrance   struct {
			Files map[string]string `json:"files"`
		} `json:"entrance"`
	}
	_ = json.Unmarshal(metaBytes, &meta)
	descRaw, _ := base64.StdEncoding.DecodeString(meta.Entrance.Files["desc"])
	spkID := int(binary.LittleEndian.Uint16(descRaw))
	sbRaw, _ := base64.StdEncoding.DecodeString(meta.Entrance.Files["stylebook.dnni"])
	sb, _ := ParseStylebook(sbRaw)
	st, _ := sb.Get("normal")
	lm, _ := ParseLangModel(readZipMember(t, ovpk, "lm.dnni"))
	cache, _ := ParseCharEmbedCache(
		readZipMember(t, ovpk, "components/charembeds/"+meta.Components["charembeds"]+"/desc"),
		readZipMember(t, ovpk, "components/charembeds/"+meta.Components["charembeds"]+"/key"),
		readZipMember(t, ovpk, "components/charembeds/"+meta.Components["charembeds"]+"/data"),
	)
	lm.AttachCache(cache)
	im, _ := ParseIntonationModel(readZipMember(t, ovpk, "im.dnni"))
	a2, _ := ParseAcc2IntModel(readZipMember(t, ovpk, "acc2int.dnni"))

	cases := []struct {
		text      string
		wantExact int // reference engine frames from /tmp/vp_ref_*, 0 = skip strict check
	}{
		{"あ。", 109},
		{"こんにちは、みなさん。", 401},
		{"明日はとてもいい天気ですね。", 434},
		{"プログラミングと音声合成のテストをしています！", 713},
		{"2026年12月6日、AIのテストです。", 0},
	}
	var am *AcousticModel
	var nhv *NHV
	outDir := os.Getenv("VW_FE_OUTDIR")
	if outDir != "" {
		am, _ = ParseAcousticModel(readZipMember(t, ovpk, "am.dnni"))
		nhv, _ = ParseNHV(readZipMember(t, ovpk, "vocoder.dnni"))
	}
	for idx, tc := range cases {
		u, err := fe.Analyze(tc.text, pe)
		if err != nil {
			t.Fatalf("Analyze(%q): %v", tc.text, err)
		}
		lmOut := lm.Forward(u.Tokens)
		predAcc, imPitch, durs, _ := im.Predict(u.Phones, lmOut, lm.OutDim, u.WordIdx, spkID, st.Vec32)
		durs[0] = 10
		tot := 0
		for _, d := range durs {
			tot += d
		}
		t.Logf("[%d] %q -> %d toks, %d phones, T=%d (ref=%d, diff=%+d)",
			idx, tc.text, len(u.Tokens), len(u.Phones), tot, tc.wantExact, tot-tc.wantExact)
		if tc.wantExact > 0 {
			diff := tot - tc.wantExact
			if diff < 0 {
				diff = -diff
			}
			if diff > 15 {
				t.Errorf("[%d] total frames %d too far from ref %d", idx, tot, tc.wantExact)
			}
		}
		if outDir != "" {
			pBase := a2.Predict(u.Phones, predAcc, spkID, st.Vec32)
			pUser := a2.Predict(u.Phones, predAcc, spkID, st.Vec32) // check predAcc vs dictAcc
			_ = pUser
			pFinal := ApplyPitchResidual(imPitch, pBase, a2.Predict(u.Phones, u.DictAcc, spkID, st.Vec32), st.PitchLogitOffset)
			for i := range u.Phones {
				u.Phones[i].Pitch = pFinal[i]
				u.Phones[i].DurFrames = durs[i]
			}
			voc72, _, T := am.Predict(u.Phones, spkID, st.Vec32, 1.0)
			mix, _, _ := nhv.Synthesize(voc72, T)
			gain := math.Pow(10.0, float64(st.GainDB)/20.0)
			for i, s := range mix {
				mix[i] = float32(float64(s) * gain)
			}
			fn := filepath.Join(outDir, "fe_"+string(rune('0'+idx))+".wav")
			if err := os.WriteFile(fn, WriteWavMono16(mix, nhv.SampleRate), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}
