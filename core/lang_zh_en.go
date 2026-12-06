package syllafmt

// lang_zh_en.go — plain-text custom user dictionary (user_dict.csv),
// English word -> katakana G2P (with compound splitting & acronym spelling),
// and optional Mandarin pinyin-to-katakana approximate readings (--zh-approx)
// for Japanese-only voicebanks.

import (
	"os"
	"strings"
	"unicode"
)

// UserDictEntry is one entry loaded from a plain-text user_dict.csv file.
// CSV format: surface,reading[,accent[,pos]]
// reading may be katakana/hiragana, or "py:<mandarin pinyin>" (e.g. "py:chong yin").
type UserDictEntry struct {
	Surface   string
	LowerSurf string // ASCII-lowercased for case-insensitive matching
	IsASCII   bool
	JaOnly    bool   // built-in Japanese-only fallback (skipped when ZhApprox=true)
	Pron      string // katakana reading
	Accent    string // optional integer nucleus ("0","3") or explicit LH ("LHHHH")
	POS1      string // default "名詞"
}

// UserDict holds sorted custom pronunciation/accent entries (longest first).
type UserDict struct {
	Entries []UserDictEntry
}

// BuiltinUserDictEntries contains tiny built-in reading fixes (so standalone
// setups without binary dic_ja.dic still pronounce voicebank names cleanly).
// Entries in user_dict.csv override these.
// Bare "重音" is marked JaOnly so Mandarin ZH dict mode still reads "加重音"
// as zhong yin (ジョンイン), while explicit "重音テト" / "重音Teto" read カサネテト.
var BuiltinUserDictEntries = []UserDictEntry{
	{Surface: "重音テト", Pron: "カサネテト", Accent: "LHHHH", POS1: "名詞"},
	{Surface: "重音 Teto", Pron: "カサネテト", Accent: "LHHHH", POS1: "名詞"},
	{Surface: "重音Teto", Pron: "カサネテト", Accent: "LHHHH", POS1: "名詞"},
	{Surface: "重音", Pron: "カサネ", Accent: "0", POS1: "名詞", JaOnly: true},
	{Surface: "フリモタン", Pron: "フリモタン", Accent: "LHHHH", POS1: "名詞"},
}

func toLowerASCII(s string) string {
	var b []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			if b == nil {
				b = []byte(s)
			}
			b[i] = c + ('a' - 'A')
		}
	}
	if b == nil {
		return s
	}
	return string(b)
}

func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca == cb {
			continue
		}
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

func isAllASCII(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// ParseUserDictCSV parses UTF-8 CSV custom dictionary text.
func ParseUserDictCSV(content string) *UserDict {
	ud := &UserDict{}
	seen := map[string]bool{}
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		line = strings.TrimPrefix(line, "\ufeff") // strip UTF-8 BOM
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fs := splitCSVFields(line)
		if len(fs) < 2 {
			continue
		}
		surf := strings.TrimSpace(fs[0])
		rawPron := strings.TrimSpace(fs[1])
		if surf == "" || rawPron == "" {
			continue
		}
		var pron string
		if len(rawPron) >= 3 && equalFoldASCII(rawPron[:3], "py:") {
			k, ok := pinyinPhraseToKatakana(strings.TrimSpace(rawPron[3:]))
			if !ok || k == "" {
				continue
			}
			pron = k
		} else {
			pron = hiraToKata(rawPron)
		}
		acc := ""
		if len(fs) >= 3 {
			acc = strings.TrimSpace(fs[2])
		}
		pos := "名詞"
		if len(fs) >= 4 && strings.TrimSpace(fs[3]) != "" {
			pos = strings.TrimSpace(fs[3])
		}
		asc := isAllASCII(surf)
		key := toLowerASCII(surf)
		if seen[key] {
			continue
		}
		seen[key] = true
		ud.Entries = append(ud.Entries, UserDictEntry{
			Surface:   surf,
			LowerSurf: key,
			IsASCII:   asc,
			Pron:      pron,
			Accent:    acc,
			POS1:      pos,
		})
	}
	for _, b := range BuiltinUserDictEntries {
		key := toLowerASCII(b.Surface)
		if !seen[key] {
			b.LowerSurf = key
			b.IsASCII = isAllASCII(b.Surface)
			ud.Entries = append(ud.Entries, b)
		}
	}
	// Sort longest surface first (by byte length) for greedy longest match.
	for i := 0; i < len(ud.Entries); i++ {
		for j := i + 1; j < len(ud.Entries); j++ {
			if len(ud.Entries[j].Surface) > len(ud.Entries[i].Surface) {
				ud.Entries[i], ud.Entries[j] = ud.Entries[j], ud.Entries[i]
			}
		}
	}
	return ud
}

// LoadUserDictCSV loads a plain-text user_dict.csv file (returning built-in
// defaults if path is empty or absent).
func LoadUserDictCSV(path string) (*UserDict, error) {
	if path == "" {
		return ParseUserDictCSV(""), nil
	}
	b, err := os.ReadFile(expandHome(path))
	if err != nil {
		if os.IsNotExist(err) {
			return ParseUserDictCSV(""), nil
		}
		return nil, err
	}
	return ParseUserDictCSV(string(b)), nil
}

func isASCIIWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

// matchAt checks if any entry matches s[pos:] in Japanese mode.
func (ud *UserDict) matchAt(s string, pos int) (UserDictEntry, int, bool) {
	return ud.matchAtMode(s, pos, false)
}

// matchAtMode checks if any entry matches s[pos:], folding ASCII case even inside
// mixed CJK+ASCII entries (e.g. "重音Teto" matches "重音teto") and enforcing ASCII
// word boundaries when an entry begins or ends with an ASCII word byte.
// When zhApprox is true, JaOnly built-in fallbacks (such as bare "重音"->カサネ)
// are skipped so Mandarin polyphone readings apply naturally.
func (ud *UserDict) matchAtMode(s string, pos int, zhApprox bool) (UserDictEntry, int, bool) {
	if ud == nil {
		return UserDictEntry{}, 0, false
	}
	rem := s[pos:]
	for _, e := range ud.Entries {
		if zhApprox && e.JaOnly {
			continue
		}
		n := len(e.Surface)
		if n == 0 || n > len(rem) {
			continue
		}
		if !equalFoldASCII(rem[:n], e.Surface) {
			continue
		}
		if isASCIIWordByte(e.Surface[0]) && pos > 0 && isASCIIWordByte(s[pos-1]) {
			continue
		}
		if isASCIIWordByte(e.Surface[n-1]) && pos+n < len(s) && isASCIIWordByte(s[pos+n]) {
			continue
		}
		return e, n, true
	}
	return UserDictEntry{}, 0, false
}

func isValidAccentSpec(acc string) bool {
	if acc == "" {
		return true
	}
	allDigits := true
	allLH := true
	for i := 0; i < len(acc); i++ {
		c := acc[i]
		if c < '0' || c > '9' {
			allDigits = false
		}
		if c != 'L' && c != 'H' && c != 'l' && c != 'h' {
			allLH = false
		}
	}
	return allDigits || allLH
}

// parseReadingOverride parses an inline ruby reading (kana or Mandarin pinyin,
// optionally prefixed with "py:") into katakana suitable for katakanaToMoras.
func parseReadingOverride(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	if len(raw) >= 3 && equalFoldASCII(raw[:3], "py:") {
		return pinyinPhraseToKatakana(strings.TrimSpace(raw[3:]))
	}
	// Check katakana / hiragana reading (allowing spaces or '・' separators).
	kata := hiraToKata(raw)
	var clean strings.Builder
	allKana := true
	for _, r := range kata {
		if unicode.IsSpace(r) || r == '・' {
			continue
		}
		if r == 'ー' || r == 'ッ' || r == 'ン' || unicode.In(r, unicode.Katakana) {
			clean.WriteRune(r)
			continue
		}
		allKana = false
		break
	}
	if allKana && clean.Len() > 0 {
		cand := clean.String()
		if moras, _ := katakanaToMoras(cand, ""); len(moras) > 0 {
			return cand, true
		}
	}
	// Otherwise try Mandarin pinyin (spaced, tone-numbered, tone-marked, or unspaced).
	return pinyinPhraseToKatakana(raw)
}

// matchInlineRuby parses an inline pronunciation override at s[pos:]:
//
//	{surface|reading}
//	{surface|reading|accent}
//
// reading may be katakana/hiragana (e.g. {重音|カサネ}, {重音|かさね|0}) or
// Mandarin pinyin (e.g. {重音|chong yin}, {重音|chongyin}, {重音|chóngyīn},
// {重音|zhong4 yin1}, {重音|py:chong yin}). Invalid or non-reading braces
// such as {foo} or {a|123} are left untouched as literal text.
func matchInlineRuby(s string, pos int) (Morpheme, int, bool) {
	if pos >= len(s) || s[pos] != '{' {
		return Morpheme{}, 0, false
	}
	closeIdx := -1
	for i := pos + 1; i < len(s); i++ {
		c := s[i]
		if c == '}' {
			closeIdx = i
			break
		}
		if c == '{' || c == '\n' || c == '\r' {
			return Morpheme{}, 0, false
		}
	}
	if closeIdx < 0 {
		return Morpheme{}, 0, false
	}
	inner := s[pos+1 : closeIdx]
	parts := strings.Split(inner, "|")
	if len(parts) != 2 && len(parts) != 3 {
		return Morpheme{}, 0, false
	}
	surface := strings.TrimSpace(parts[0])
	reading := strings.TrimSpace(parts[1])
	if surface == "" || reading == "" {
		return Morpheme{}, 0, false
	}
	accent := ""
	if len(parts) == 3 {
		accent = strings.TrimSpace(parts[2])
		if !isValidAccentSpec(accent) {
			return Morpheme{}, 0, false
		}
		accent = strings.ToUpper(accent)
	}
	kata, ok := parseReadingOverride(reading)
	if !ok || kata == "" {
		return Morpheme{}, 0, false
	}
	return Morpheme{
		Surface:      surface,
		POS1:         "名詞",
		POS2:         "普通名詞",
		Pron:         kata,
		AType:        accent,
		FromUserDict: true,
	}, closeIdx - pos + 1, true
}

// --- English -> Katakana G2P (with dictionary + compound splitting + rules) ---

var commonEnKata = map[string]string{
	"voice": "ボイス", "weak": "ウィーク", "peak": "ピーク", "week": "ウィーク",
	"hello": "ハロー", "hi": "ハイ", "hey": "ヘイ", "bye": "バイ", "goodbye": "グッバイ",
	"world": "ワールド", "word": "ワード", "work": "ワーク", "good": "グッド",
	"morning": "モーニング", "night": "ナイト", "evening": "イブニング", "day": "デイ", "today": "トゥデイ",
	"thank": "サンク", "thanks": "サンクス", "you": "ユー", "your": "ユア", "me": "ミー", "my": "マイ",
	"we": "ウィー", "us": "アス", "our": "アワー", "they": "ゼイ", "them": "ゼム",
	"he": "ヒー", "she": "シー", "it": "イット", "this": "ディス", "that": "ザット",
	"these": "ジーズ", "those": "ゾーズ", "is": "イズ", "are": "アー", "was": "ワズ", "were": "ワー",
	"be": "ビー", "been": "ビーン", "have": "ハブ", "has": "ハズ", "had": "ハッド",
	"do": "ドゥー", "does": "ダズ", "did": "ディド", "done": "ダン",
	"can": "キャン", "could": "クッド", "will": "ウィル", "would": "ウッド", "should": "シュッド",
	"not": "ノット", "no": "ノー", "yes": "イエス", "ok": "オーケー", "okay": "オーケー",
	"the": "ザ", "and": "アンド", "or": "オア", "but": "バット", "for": "フォー", "from": "フロム",
	"with": "ウィズ", "to": "トゥー", "of": "オブ", "in": "イン", "on": "オン", "at": "アット",
	"by": "バイ", "as": "アズ", "if": "イフ", "so": "ソー", "up": "アップ", "out": "アウト",
	"all": "オール", "one": "ワン", "two": "ツー", "three": "スリー", "four": "フォー", "five": "ファイブ",
	"six": "シックス", "seven": "セブン", "eight": "エイト", "nine": "ナイン", "ten": "テン", "zero": "ゼロ",
	"new": "ニュー", "old": "オールド", "big": "ビッグ", "small": "スモール", "long": "ロング", "short": "ショート",
	"fast": "ファスト", "slow": "スロー", "high": "ハイ", "low": "ロー", "free": "フリー", "full": "フル",
	"love": "ラブ", "like": "ライク", "happy": "ハッピー", "fun": "ファン", "sad": "サッド", "angry": "アングリー",
	"nice": "ナイス", "great": "グレート", "cool": "クール", "super": "スーパー", "best": "ベスト",
	"please": "プリーズ", "sorry": "ソーリー", "welcome": "ウェルカム", "time": "タイム", "now": "ナウ",
	"name": "ネーム", "home": "ホーム", "life": "ライフ", "live": "ライブ", "dream": "ドリーム", "star": "スター",
	"music": "ミュージック", "song": "ソング", "sound": "サウンド", "audio": "オーディオ", "video": "ビデオ",
	"speech": "スピーチ", "synth": "シンセ", "text": "テキスト", "talk": "トーク", "say": "セイ", "play": "プレイ",
	"game": "ゲーム", "player": "プレイヤー", "stream": "ストリーム", "channel": "チャンネル", "radio": "ラジオ",
	"test": "テスト", "demo": "デモ", "mode": "モード", "code": "コード", "data": "データ", "file": "ファイル",
	"open": "オープン", "close": "クローズ", "source": "ソース", "build": "ビルド", "run": "ラン", "start": "スタート",
	"stop": "ストップ", "save": "セーブ", "load": "ロード", "list": "リスト", "bank": "バンク", "banks": "バンクス",
	"config": "コンフィグ", "install": "インストール", "update": "アップデート", "version": "バージョン",
	"engine": "エンジン", "model": "モデル", "system": "システム", "server": "サーバー", "client": "クライアント",
	"web": "ウェブ", "net": "ネット", "app": "アプリ", "tool": "ツール", "user": "ユーザー", "dict": "ディクト",
	"linux": "リナックス", "windows": "ウィンドウズ", "mac": "マック", "apple": "アップル", "google": "グーグル",
	"github": "ギットハブ", "git": "ギット", "go": "ゴー", "golang": "ゴーラング", "python": "パイソン", "rust": "ラスト",
	"java": "ジャバ", "script": "スクリプト", "type": "タイプ", "json": "ジェイソン", "wav": "ワブ",
	"pitch": "ピッチ", "speed": "スピード", "style": "スタイル", "emotion": "エモーション", "power": "パワー",
	"sweet": "スウィート", "whisper": "ウィスパー", "neutral": "ニュートラル", "normal": "ノーマル",
	"pure": "ピュア", "fastly": "ファストリー", "ready": "レディ", "check": "チェック", "error": "エラー",
	"help": "ヘルプ", "info": "インフォ", "debug": "デバッグ", "output": "アウトプット", "input": "インプット",
	"make": "メイク", "take": "テイク", "give": "ギブ", "get": "ゲット", "use": "ユース", "read": "リード", "write": "ライト",
	"english": "イングリッシュ", "japanese": "ジャパニーズ", "chinese": "チャイニーズ", "tokyo": "トーキョー",
	"japan": "ジャパン", "china": "チャイナ", "coffee": "コーヒー", "tea": "ティー", "water": "ウォーター",
	"cat": "キャット", "dog": "ドッグ", "book": "ブック", "note": "ノート", "page": "ページ", "line": "ライン",
	"news": "ニュース", "post": "ポスト", "mail": "メール", "chat": "チャット", "bot": "ボット",
	"teto": "テト", "kasane": "カサネ", "jashin": "ジャシン", "chan": "チャン", "miku": "ミク",
	"pro": "プロ", "max": "マックス", "mini": "ミニ", "lite": "ライト", "plus": "プラス", "core": "コア",
	"anti": "アンチ", "gravity": "グラビティ", "auto": "オート", "smart": "スマート", "cloud": "クラウド",
	"local": "ローカル", "device": "デバイス", "memory": "メモリー", "cache": "キャッシュ", "key": "キー",
	"openai": "オープンエーアイ", "format": "フォーマット", "default": "デフォルト", "custom": "カスタム",
	"speaker": "スピーカー", "narrator": "ナレーター", "flac": "フラック", "opus": "オーパス",
	"example": "エグザンプル", "studio": "スタジオ", "youtube": "ユーチューブ", "discord": "ディスコード",
}

func isAllUpperASCII(s string) bool {
	letters := 0
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			letters++
		} else if r >= 'a' && r <= 'z' {
			return false
		}
	}
	return letters > 0
}

func normalizeFullwidthASCII(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'Ａ' && r <= 'Ｚ':
			b.WriteRune('A' + (r - 'Ａ'))
		case r >= 'ａ' && r <= 'ｚ':
			b.WriteRune('a' + (r - 'ａ'))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// englishWordToKatakana converts one ASCII alphabetic word to approximate
// Japanese katakana. Short ALL-CAPS acronyms (e.g. AI, CLI, TTS) spell out.
func englishWordToKatakana(word string) string {
	w := normalizeFullwidthASCII(word)
	if w == "" {
		return ""
	}
	// Short all-uppercase acronyms (<=5 chars) read letter-by-letter unless "OK".
	if isAllUpperASCII(w) && len(w) <= 5 {
		if w == "OK" {
			return "オーケー"
		}
		var b strings.Builder
		for _, r := range w {
			if k, ok := asciiLetterKata[r]; ok {
				b.WriteString(k)
			}
		}
		return b.String()
	}
	low := strings.ToLower(w)
	if k, ok := commonEnKata[low]; ok {
		return k
	}
	// Try CamelCase splitting first (e.g. VoiceWeak -> Voice + Weak).
	if parts := splitCamelASCII(w); len(parts) > 1 {
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(englishWordToKatakana(p))
		}
		return b.String()
	}
	// Try 2- or 3-part dictionary compound split (e.g. voiceweak -> voice + weak).
	if k, ok := splitKnownCompound(low, 0); ok {
		return k
	}
	return englishRuleToKatakana(low)
}

func splitCamelASCII(w string) []string {
	var parts []string
	start := 0
	for i := 1; i < len(w); i++ {
		prevLow := w[i-1] >= 'a' && w[i-1] <= 'z'
		curUp := w[i] >= 'A' && w[i] <= 'Z'
		if prevLow && curUp {
			parts = append(parts, w[start:i])
			start = i
		}
	}
	parts = append(parts, w[start:])
	return parts
}

func splitKnownCompound(low string, depth int) (string, bool) {
	if depth > 3 || len(low) < 4 {
		return "", false
	}
	for cut := len(low) - 2; cut >= 2; cut-- {
		left, right := low[:cut], low[cut:]
		lk, okL := commonEnKata[left]
		if !okL {
			continue
		}
		if rk, okR := commonEnKata[right]; okR {
			return lk + rk, true
		}
		if rk, okR := splitKnownCompound(right, depth+1); okR {
			return lk + rk, true
		}
	}
	return "", false
}

// englishRuleToKatakana applies clean grapheme-to-katakana rules for unknown words.
func englishRuleToKatakana(w string) string {
	// Strip silent trailing 'e' when preceded by consonant and word length >= 4.
	silentE := false
	isV := func(c byte) bool {
		return c == 'a' || c == 'e' || c == 'i' || c == 'o' || c == 'u' || c == 'y'
	}
	if len(w) >= 4 && w[len(w)-1] == 'e' && !isV(w[len(w)-2]) &&
		!strings.HasSuffix(w, "le") && !strings.HasSuffix(w, "re") {
		silentE = true
		w = w[:len(w)-1]
	}

	var b strings.Builder
	i := 0
	n := len(w)
	match := func(s string) bool { return strings.HasPrefix(w[i:], s) }
	cv := func(c string, v byte) string {
		table := map[string][5]string{
			"k":  {"カ", "キ", "ク", "ケ", "コ"},
			"g":  {"ガ", "ギ", "グ", "ゲ", "ゴ"},
			"s":  {"サ", "シ", "ス", "セ", "ソ"},
			"z":  {"ザ", "ジ", "ズ", "ゼ", "ゾ"},
			"t":  {"タ", "ティ", "トゥ", "テ", "ト"},
			"d":  {"ダ", "ディ", "ドゥ", "デ", "ド"},
			"n":  {"ナ", "ニ", "ヌ", "ネ", "ノ"},
			"h":  {"ハ", "ヒ", "フ", "ヘ", "ホ"},
			"f":  {"ファ", "フィ", "フ", "フェ", "フォ"},
			"b":  {"バ", "ビ", "ブ", "ベ", "ボ"},
			"p":  {"パ", "ピ", "プ", "ペ", "ポ"},
			"m":  {"マ", "ミ", "ム", "メ", "モ"},
			"r":  {"ラ", "リ", "ル", "レ", "ロ"},
			"w":  {"ワ", "ウィ", "ウ", "ウェ", "ウォ"},
			"v":  {"ヴァ", "ヴィ", "ヴ", "ヴェ", "ヴォ"},
			"y":  {"ヤ", "イ", "ユ", "イェ", "ヨ"},
			"sh": {"シャ", "シ", "シュ", "シェ", "ショ"},
			"ch": {"チャ", "チ", "チュ", "チェ", "チョ"},
			"j":  {"ジャ", "ジ", "ジュ", "ジェ", "ジョ"},
			"ts": {"ツァ", "ツィ", "ツ", "ツェ", "ツォ"},
		}
		idx := map[byte]int{'a': 0, 'i': 1, 'u': 2, 'e': 3, 'o': 4}[v]
		if row, ok := table[c]; ok {
			return row[idx]
		}
		return ""
	}
	coda := map[string]string{
		"k": "ク", "g": "グ", "s": "ス", "z": "ズ", "t": "ト", "d": "ド",
		"n": "ン", "m": "ム", "p": "プ", "b": "ブ", "f": "フ", "v": "ブ",
		"r": "ー", "l": "ル", "h": "", "w": "ウ", "sh": "シュ", "ch": "ッチ",
		"j": "ジ", "ts": "ツ", "ng": "ング",
	}

	for i < n {
		// Common suffixes.
		switch {
		case w[i:] == "tion" || w[i:] == "sion":
			b.WriteString("ション")
			return b.String()
		case w[i:] == "ment":
			b.WriteString("メント")
			return b.String()
		case w[i:] == "ness":
			b.WriteString("ネス")
			return b.String()
		case w[i:] == "able":
			b.WriteString("エーブル")
			return b.String()
		case w[i:] == "ing" && i >= 2:
			b.WriteString("イング")
			return b.String()
		case w[i:] == "er" && i >= 2:
			b.WriteString("アー")
			return b.String()
		case w[i:] == "or" && i >= 2:
			b.WriteString("アー")
			return b.String()
		case w[i:] == "le" && i >= 2:
			b.WriteString("ル")
			return b.String()
		case w[i:] == "ck":
			b.WriteString("ック")
			return b.String()
		}

		// Double consonant -> sokuon (skip doubled l/n/m/r/s at end).
		if i+1 < n && w[i] == w[i+1] && !isV(w[i]) {
			if w[i] == 'p' || w[i] == 't' || w[i] == 'k' || w[i] == 'c' || w[i] == 'b' || w[i] == 'd' || w[i] == 'g' {
				b.WriteString("ッ")
			}
			i++
			continue
		}

		// Multi-char consonants.
		cons := ""
		clen := 0
		switch {
		case match("tch"):
			b.WriteString("ッ")
			cons, clen = "ch", 3
		case match("sh"):
			cons, clen = "sh", 2
		case match("ch"):
			cons, clen = "ch", 2
		case match("th"):
			cons, clen = "s", 2
		case match("ph"):
			cons, clen = "f", 2
		case match("wh"):
			cons, clen = "w", 2
		case match("qu"):
			b.WriteString("ク")
			cons, clen = "w", 2
		case match("ck"):
			b.WriteString("ッ")
			cons, clen = "k", 2
		case match("ng"):
			b.WriteString("ング")
			i += 2
			continue
		case match("kn") && i == 0:
			cons, clen = "n", 2
		case match("wr") && i == 0:
			cons, clen = "r", 2
		case match("ts"):
			cons, clen = "ts", 2
		case w[i] == 'x':
			b.WriteString("クス")
			i++
			continue
		case !isV(w[i]):
			c := w[i]
			switch c {
			case 'c':
				if i+1 < n && (w[i+1] == 'e' || w[i+1] == 'i' || w[i+1] == 'y') {
					cons = "s"
				} else {
					cons = "k"
				}
			case 'l':
				cons = "r"
			case 'q':
				cons = "k"
			default:
				cons = string(c)
			}
			clen = 1
		}

		if cons != "" {
			i += clen
			// Read following vowel cluster if present.
			if i < n && isV(w[i]) {
				v, extra, vlen := readEnVowel(w[i:], silentE && i+1 == n)
				b.WriteString(cv(cons, v))
				b.WriteString(extra)
				i += vlen
			} else if cons == "n" && i < n && (w[i] == 'b' || w[i] == 'p' || w[i] == 'm') {
				b.WriteString("ン")
			} else if w[i-clen] == 'l' {
				b.WriteString("ル")
			} else {
				b.WriteString(coda[cons])
			}
			continue
		}

		// Bare vowel cluster.
		v, extra, vlen := readEnVowel(w[i:], silentE && i+1 == n)
		vm := map[byte]string{'a': "ア", 'i': "イ", 'u': "ウ", 'e': "エ", 'o': "オ"}
		b.WriteString(vm[v])
		b.WriteString(extra)
		i += vlen
	}
	res := b.String()
	if res == "" {
		return asciiSpell(w)
	}
	return res
}

func readEnVowel(s string, longBySilentE bool) (first byte, tail string, consumed int) {
	switch {
	case strings.HasPrefix(s, "ee"), strings.HasPrefix(s, "ea"):
		return 'i', "ー", 2
	case strings.HasPrefix(s, "oo"):
		return 'u', "ー", 2
	case strings.HasPrefix(s, "ou"), strings.HasPrefix(s, "ow"):
		return 'a', "ウ", 2
	case strings.HasPrefix(s, "oi"), strings.HasPrefix(s, "oy"):
		return 'o', "イ", 2
	case strings.HasPrefix(s, "ai"), strings.HasPrefix(s, "ay"):
		return 'e', "イ", 2
	case strings.HasPrefix(s, "au"), strings.HasPrefix(s, "aw"):
		return 'o', "ー", 2
	case strings.HasPrefix(s, "ei"), strings.HasPrefix(s, "ey"):
		return 'e', "イ", 2
	case strings.HasPrefix(s, "ie"):
		return 'i', "ー", 2
	case strings.HasPrefix(s, "oa"):
		return 'o', "ー", 2
	case strings.HasPrefix(s, "ue"), strings.HasPrefix(s, "ew"):
		return 'u', "ー", 2
	case strings.HasPrefix(s, "ar"):
		return 'a', "ー", 2
	case strings.HasPrefix(s, "or"):
		return 'o', "ー", 2
	case strings.HasPrefix(s, "er"), strings.HasPrefix(s, "ir"), strings.HasPrefix(s, "ur"):
		return 'a', "ー", 2
	}
	switch s[0] {
	case 'a':
		if longBySilentE {
			return 'e', "イ", 1
		}
		return 'a', "", 1
	case 'e':
		if longBySilentE {
			return 'i', "ー", 1
		}
		return 'e', "", 1
	case 'i':
		if longBySilentE {
			return 'a', "イ", 1
		}
		return 'i', "", 1
	case 'o':
		if longBySilentE {
			return 'o', "ー", 1
		}
		return 'o', "", 1
	case 'u':
		if longBySilentE {
			return 'u', "ー", 1
		}
		return 'a', "", 1
	case 'y':
		return 'i', "", 1
	}
	return 'a', "", 1
}

func asciiSpell(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if k, ok := asciiLetterKata[r]; ok {
			b.WriteString(k)
		}
	}
	return b.String()
}

func isASCIILetterRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
		(r >= 'ａ' && r <= 'ｚ') || (r >= 'Ａ' && r <= 'Ｚ')
}

func hasJapaneseKana(s string) bool {
	for _, r := range s {
		if (r >= 'ぁ' && r <= 'ゖ') || (r >= 'ァ' && r <= 'ヶ') {
			return true
		}
	}
	return false
}

func isHanRune(r rune) bool {
	return unicode.Is(unicode.Han, r)
}
