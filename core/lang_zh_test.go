package syllafmt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mozillazg/go-pinyin"
)

func TestAllGoPinyinHanziProduceValidPhones(t *testing.T) {
	if len(pinyin.PinyinDict) < 40000 {
		t.Fatalf("unexpectedly small PinyinDict: %d", len(pinyin.PinyinDict))
	}
	for cp := range pinyin.PinyinDict {
		r := rune(cp)
		kata, ok := hanziToKatakana(r)
		if !ok || kata == "" {
			t.Fatalf("U+%04X (%c) failed hanziToKatakana (raw=%q)", cp, r, pinyin.PinyinDict[cp])
		}
		moras, _ := katakanaToMoras(kata, "")
		if len(moras) == 0 {
			t.Fatalf("U+%04X (%c) kata=%q produced 0 moras", cp, r, kata)
		}
		// Ensure every non-long-vowel rune mapped cleanly (no bogus/unhandled letters).
		for _, kr := range kata {
			if kr == 'ー' || kr == 'ッ' || kr == 'ン' {
				continue
			}
			if _, ok := kataMono[kr]; !ok {
				t.Fatalf("U+%04X (%c) kata=%q contains unsupported rune %q", cp, r, kata, kr)
			}
		}
	}
}

func TestZhApproxDistinguishesUmlautAndPolyphones(t *testing.T) {
	// ü vs u distinction
	lv, _ := hanziToKatakana('绿')
	lu, _ := hanziToKatakana('路')
	if lv == lu {
		t.Fatalf("expected 绿 (%s) != 路 (%s)", lv, lu)
	}
	nv, _ := hanziToKatakana('女')
	nu, _ := hanziToKatakana('努')
	if nv == nu {
		t.Fatalf("expected 女 (%s) != 努 (%s)", nv, nu)
	}

	dicDir, userDic, ok := LocateDicDir("")
	if !ok {
		t.Skip("MeCab dictionary not installed")
	}
	fe, err := LoadJapaneseFrontend(dicDir, userDic)
	if err != nil {
		t.Fatal(err)
	}
	opts := DefaultSynthOptions()
	opts.ZhApprox = true

	// User's exact bug-report sentence (contains many chars missing from old 460-char map:
	// 启, 变, 解, 决, etc. + mixed English "dict" + traditional chars + decimals).
	sent := "启用中文dict时，有不少文字都没了或者变成了日语发音，看看怎么解决，加一个开关还是什么别的！繁體測試 1.0"
	morphs := fe.tokenizeChunkWithOptions(sent, opts)
	var prons []string
	for _, m := range morphs {
		if m.Surface == "，" || m.Surface == "！" || strings.TrimSpace(m.Surface) == "" {
			continue
		}
		if m.Pron == "" {
			t.Fatalf("dropped character/token %q in ZH approx mode!", m.Surface)
		}
		prons = append(prons, m.Surface+"="+m.Pron)
	}
	t.Logf("ZH approx tokens: %s", strings.Join(prons, " "))

	// Polyphone checks
	checkHas := func(text, wantSub string) {
		t.Helper()
		ms := fe.tokenizeChunkWithOptions(text, opts)
		var all strings.Builder
		for _, m := range ms {
			all.WriteString(m.Pron)
		}
		if !strings.Contains(all.String(), wantSub) {
			t.Fatalf("%q -> %q, want substring %q", text, all.String(), wantSub)
		}
	}
	checkHas("音乐快乐", "インユエクワイラ")
	checkHas("银行运行", "インハンユンシン")
	checkHas("睡觉觉得", "シュイジャオジュエダ")
	checkHas("重新重要", "チョンシンジョンヤオ")
	checkHas("便宜方便", "ピエンイーファンビエン")
	checkHas("RTF为1.0", "イーディエンリン")
}

func TestAllZhPhrasesProduceValidPhones(t *testing.T) {
	loadZhPhrases()
	if len(zhPhraseMap) < 2800 {
		t.Fatalf("expected pruned phrase-pinyin-data table >= 2800 entries, got %d", len(zhPhraseMap))
	}
	for word, syls := range zhPhraseMap {
		parts := strings.Fields(syls)
		if len(parts) == 0 {
			t.Fatalf("phrase %q has empty syllables", word)
		}
		var kb strings.Builder
		for _, s := range parts {
			k := pinyinSyllableToKatakana(s)
			if k == "" {
				t.Fatalf("phrase %q syllable %q mapped to empty katakana", word, s)
			}
			kb.WriteString(k)
		}
		kata := kb.String()
		moras, _ := katakanaToMoras(kata, "")
		if len(moras) == 0 {
			t.Fatalf("phrase %q kata=%q produced 0 moras", word, kata)
		}
		for _, kr := range kata {
			if kr == 'ー' || kr == 'ッ' || kr == 'ン' {
				continue
			}
			if _, ok := kataMono[kr]; !ok {
				t.Fatalf("phrase %q kata=%q contains unsupported rune %q", word, kata, kr)
			}
		}
	}
}

func TestPinyinPhraseParserAndInlineRuby(t *testing.T) {
	// Spaced, tone-numbered, tone-marked, unspaced, DP non-greedy, umlauts, apostrophe.
	pyCases := []struct {
		in   string
		want string
	}{
		{"chong yin", "チョンイン"},
		{"chongyin", "チョンイン"},
		{"chóngyīn", "チョンイン"},
		{"chong2 yin1", "チョンイン"},
		{"chong2yin1", "チョンイン"},
		{"zhong4 yin1", "ジョンイン"},
		{"xi'an", "シアン"},
		{"binguan", "ビングワン"}, // DP avoids greedy "bing"+"uan" dead-end
		{"lǜ xíng", "リューシン"},
		{"lu:4", "リュー"},
		{"lue", "リュエ"},
		{"nü", "ニュー"},
	}
	for _, tc := range pyCases {
		got, ok := pinyinPhraseToKatakana(tc.in)
		if !ok || got != tc.want {
			t.Errorf("pinyinPhraseToKatakana(%q) = (%q, %v), want (%q, true)", tc.in, got, ok, tc.want)
		}
	}
	for _, bad := range []string{"", "123", "bar", "tom", "mon", "foo@bar", "hello world"} {
		if got, ok := pinyinPhraseToKatakana(bad); ok {
			t.Errorf("pinyinPhraseToKatakana(%q) unexpectedly succeeded with %q", bad, got)
		}
	}

	// Inline ruby valid cases.
	if m, n, ok := matchInlineRuby("{重音|カサネ}Teto", 0); !ok || m.Surface != "重音" || m.Pron != "カサネ" || n != len("{重音|カサネ}") {
		t.Fatalf("ruby kana failed: ok=%v n=%d m=%+v", ok, n, m)
	}
	if m, _, ok := matchInlineRuby("{重音|かさね|lhh}", 0); !ok || m.Pron != "カサネ" || m.AType != "LHH" {
		t.Fatalf("ruby hira+accent failed: ok=%v m=%+v", ok, m)
	}
	if m, _, ok := matchInlineRuby("{重音|chongyin}", 0); !ok || m.Pron != "チョンイン" {
		t.Fatalf("ruby concat pinyin failed: ok=%v m=%+v", ok, m)
	}
	if m, _, ok := matchInlineRuby("{重音|py:zhong4 yin1|0}", 0); !ok || m.Pron != "ジョンイン" || m.AType != "0" {
		t.Fatalf("ruby py: prefix failed: ok=%v m=%+v", ok, m)
	}
	// Literal / non-reading braces stay untouched.
	for _, lit := range []string{"{foo}", "{a|123}", "{a|bar}", "{a|tom}", "{a|カサネ|bad}", "{|カサネ}", "{a|}", "{a\n|カサネ}", "{a{b}|カサネ}"} {
		if m, _, ok := matchInlineRuby(lit, 0); ok {
			t.Errorf("matchInlineRuby(%q) should fail, got %+v", lit, m)
		}
	}

	// UserDict py: reading & mixed-script case-insensitive override.
	ud := ParseUserDictCSV("重音teto,py:chong yin te tuo,0,名詞\n银行,py:yinhang\n")
	if e, _, ok := ud.matchAtMode("我是重音Teto", len("我是"), true); !ok || e.Pron != "チョンインタートゥオ" {
		t.Fatalf("expected user py: override on 重音Teto, got ok=%v e=%+v", ok, e)
	}
	if e, _, ok := ud.matchAtMode("银行", 0, true); !ok || e.Pron != "インハン" {
		t.Fatalf("expected user py: override on 银行, got ok=%v e=%+v", ok, e)
	}

	// End-to-end polyphone + builtin + inline ruby checks with MeCab frontend.
	dicDir, userDic, ok := LocateDicDir("")
	if !ok {
		t.Skip("MeCab dictionary not installed")
	}
	fe, err := LoadJapaneseFrontend(dicDir, userDic)
	if err != nil {
		t.Fatal(err)
	}
	defaultUD := ParseUserDictCSV("")
	opts := DefaultSynthOptions()
	opts.ZhApprox = true

	// Verify buildNormalizedSpanMapMode even without an .ovpk file.
	raw := "我是{重音|カサネ}Teto，0.5秒"
	rawSpan := make([]int, len(raw))
	for i := range rawSpan {
		if i >= strings.Index(raw, "，") {
			rawSpan[i] = 1
		}
	}
	norm, nSpan := buildNormalizedSpanMapMode(raw, rawSpan, defaultUD, true)
	wantNorm := "我是重音Teto，零点五秒"
	if norm != wantNorm {
		t.Fatalf("buildNormalizedSpanMapMode norm = %q, want %q", norm, wantNorm)
	}
	if len(nSpan) != len(norm) {
		t.Fatalf("len(nSpan)=%d != len(norm)=%d", len(nSpan), len(norm))
	}
	if nSpan[strings.Index(norm, "零")] != 1 || nSpan[strings.Index(norm, "重音")] != 0 {
		t.Fatalf("span indices misaligned for norm=%q", norm)
	}

	ovpk := filepath.Join("..", "邪神ちゃん.ovpk")
	if _, err := os.Stat(ovpk); err != nil {
		t.Skip("邪神ちゃん.ovpk not present")
	}
	pe, err := ParsePhoneEncoder(readZipMember(t, ovpk, "pe.dnni"))
	if err != nil {
		t.Fatal(err)
	}

	// Helper returning concatenated morpheme surface strings.
	analyzeSurfaces := func(text string, dict *UserDict, o SynthOptions) string {
		t.Helper()
		u, err := fe.AnalyzeWithOptions(text, pe, dict, o)
		if err != nil {
			t.Fatalf("AnalyzeWithOptions(%q): %v", text, err)
		}
		var sb strings.Builder
		for _, m := range u.Morphemes {
			sb.WriteString(m.Surface)
		}
		return sb.String()
	}
	joinProns := func(text string, dict *UserDict, o SynthOptions) string {
		t.Helper()
		u, err := fe.AnalyzeWithOptions(text, pe, dict, o)
		if err != nil {
			t.Fatalf("AnalyzeWithOptions(%q): %v", text, err)
		}
		var sb strings.Builder
		for _, m := range u.Morphemes {
			sb.WriteString(m.Pron)
		}
		return sb.String()
	}
	phStress := joinProns("这里要加重音", defaultUD, opts)
	phTeto := joinProns("我是重音Teto", defaultUD, opts)
	if strings.Contains(phStress, "カサネ") {
		t.Fatalf("这里要加重音 wrongly read as Japanese kasane: %s", phStress)
	}
	if !strings.Contains(phStress, "ジョンイン") {
		t.Fatalf("这里要加重音 expected zhong yin (ジョンイン), got: %s", phStress)
	}
	if !strings.Contains(phTeto, "カサネテト") {
		t.Fatalf("我是重音Teto expected カサネテト, got: %s", phTeto)
	}
	phTetoLower := joinProns("我是重音teto", defaultUD, opts)
	if !strings.Contains(phTetoLower, "カサネテト") {
		t.Fatalf("我是重音teto expected カサネテト, got: %s", phTetoLower)
	}
	phTetoSpace := joinProns("我是重音 Teto", defaultUD, opts)
	if !strings.Contains(phTetoSpace, "カサネテト") {
		t.Fatalf("我是重音 Teto expected カサネテト, got: %s", phTetoSpace)
	}
	// Inline ruby disambiguates identical words in the same sentence, even over custom UserDict.
	phSame := joinProns("{重音|カサネ}要读{重音|chong yin}还是{重音|zhong yin}", defaultUD, opts)
	if !strings.Contains(phSame, "カサネ") || !strings.Contains(phSame, "チョンイン") || !strings.Contains(phSame, "ジョンイン") {
		t.Fatalf("inline ruby disambiguation failed: %s", phSame)
	}
	// Japanese mode keeps bare 重音 -> カサネ.
	jaOpts := DefaultSynthOptions()
	if phJA := joinProns("重音です", defaultUD, jaOpts); !strings.Contains(phJA, "カサネ") {
		t.Fatalf("Japanese mode bare 重音 expected カサネ, got: %s", phJA)
	}
	// Escaped braces do not trigger ruby (both 重音=ジョンイン and literal カサネ remain).
	surfJoin := analyzeSurfaces(`\{重音|カサネ\}`, defaultUD, opts)
	if !strings.Contains(surfJoin, "{") || !strings.Contains(surfJoin, "}") {
		t.Fatalf("escaped braces lost: %q", surfJoin)
	}
	if escPron := joinProns(`\{重音|カサネ\}`, defaultUD, opts); !strings.Contains(escPron, "ジョンイン") || !strings.Contains(escPron, "カサネ") {
		t.Fatalf("escaped ruby should keep both 重音(ジョンイン) and カサネ, got: %s", escPron)
	}

	// Broader phrase-pinyin-data polyphone coverage (check exact target syllable readings).
	wantSub := func(text, sub string) {
		t.Helper()
		got := joinProns(text, defaultUD, opts)
		if !strings.Contains(got, sub) {
			t.Errorf("%q -> %q, want substring %q", text, got, sub)
		}
	}
	wantSub("着火", pinyinSyllableToKatakana("zhao"))
	wantSub("看着", pinyinSyllableToKatakana("zhe"))
	wantSub("校对", pinyinSyllableToKatakana("jiao"))
	wantSub("学校", pinyinSyllableToKatakana("xiao"))
	wantSub("角色", pinyinSyllableToKatakana("jue"))
	wantSub("角落", pinyinSyllableToKatakana("jiao"))
	wantSub("人参", pinyinSyllableToKatakana("shen"))
	wantSub("参加", pinyinSyllableToKatakana("can"))
	wantSub("星宿", pinyinSyllableToKatakana("xiu"))
	wantSub("宿舍", pinyinSyllableToKatakana("su"))
	wantSub("模样", pinyinSyllableToKatakana("mu"))
	wantSub("模型", pinyinSyllableToKatakana("mo"))
	wantSub("恐吓", pinyinSyllableToKatakana("he"))
	wantSub("吓唬", pinyinSyllableToKatakana("xia"))
	wantSub("朝阳", pinyinSyllableToKatakana("zhao"))
	wantSub("朝向", pinyinSyllableToKatakana("chao"))
	wantSub("重庆", pinyinSyllableToKatakana("chong"))
	wantSub("厦门", pinyinSyllableToKatakana("xia"))
	wantSub("六安", pinyinSyllableToKatakana("lu"))
	wantSub("行长", pinyinSyllableToKatakana("hang")+pinyinSyllableToKatakana("zhang"))
	wantSub("那些", pinyinSyllableToKatakana("na"))
	wantSub("单于", pinyinSyllableToKatakana("chan"))
	wantSub("简单", pinyinSyllableToKatakana("dan"))
}
