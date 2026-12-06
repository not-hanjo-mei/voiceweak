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
// CSV format: surface,katakana_reading[,accent[,pos]]
type UserDictEntry struct {
	Surface   string
	LowerSurf string // lowercased for case-insensitive ASCII matching
	IsASCII   bool
	Pron      string // katakana reading
	Accent    string // optional integer nucleus ("0","3") or explicit LH ("LHHHH")
	POS1      string // default "名詞"
}

// UserDict holds sorted custom pronunciation/accent entries (longest first).
type UserDict struct {
	Entries []UserDictEntry
}

// BuiltinUserDictEntries contains tiny built-in reading fixes (so standalone
// setups without binary dic_ja.dic still pronounce voicebank names
// cleanly). Entries in user_dict.csv override these.
var BuiltinUserDictEntries = []UserDictEntry{
	{Surface: "重音", Pron: "カサネ", Accent: "0", POS1: "名詞"},
	{Surface: "フリモタン", Pron: "フリモタン", Accent: "LHHHH", POS1: "名詞"},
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
		pron := hiraToKata(strings.TrimSpace(fs[1]))
		if surf == "" || pron == "" {
			continue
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
		key := surf
		if asc {
			key = strings.ToLower(surf)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		ud.Entries = append(ud.Entries, UserDictEntry{
			Surface:   surf,
			LowerSurf: strings.ToLower(surf),
			IsASCII:   asc,
			Pron:      pron,
			Accent:    acc,
			POS1:      pos,
		})
	}
	for _, b := range BuiltinUserDictEntries {
		key := b.Surface
		if !seen[key] {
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

// matchAt checks if any entry matches s[pos:], honoring ASCII word boundaries
// for ASCII entries so e.g. "go" doesn't clobber inside "good".
func (ud *UserDict) matchAt(s string, pos int) (UserDictEntry, int, bool) {
	if ud == nil {
		return UserDictEntry{}, 0, false
	}
	rem := s[pos:]
	for _, e := range ud.Entries {
		n := len(e.Surface)
		if n == 0 || n > len(rem) {
			continue
		}
		if e.IsASCII {
			if !strings.EqualFold(rem[:n], e.Surface) {
				continue
			}
			if pos > 0 && isASCIIWordByte(s[pos-1]) {
				continue
			}
			if pos+n < len(s) && isASCIIWordByte(s[pos+n]) {
				continue
			}
			return e, n, true
		}
		if strings.HasPrefix(rem, e.Surface) {
			return e, n, true
		}
	}
	return UserDictEntry{}, 0, false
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

// --- Optional Mandarin -> Katakana approximate table (--zh-approx) ---
// Covers common daily Mandarin characters for approximate "Japanese-accented
// Chinese" synthesis on Japanese-only voicebanks. Extensible via user_dict.csv.
var zhApproxKata = map[rune]string{
	'你': "ニー", '您': "ニン", '好': "ハオ", '我': "ウォー", '们': "メン", '他': "ター", '她': "ター", '它': "ター",
	'是': "シー", '的': "ダ", '了': "ラ", '在': "ツァイ", '有': "ヨウ", '没': "メイ", '不': "ブー", '别': "ビエ",
	'这': "ジャー", '那': "ナー", '哪': "ナー", '谁': "シェイ", '什': "シェン", '么': "マ", '怎': "ツェン", '样': "ヤン",
	'吗': "マ", '呢': "ナ", '吧': "バ", '啊': "アー", '哦': "オー", '哇': "ワー", '哈': "ハー", '啦': "ラー",
	'嘛': "マー", '呀': "ヤー", '喂': "ウェイ", '嗯': "ン", '哎': "アイ", '哟': "ヨー",
	'很': "ヘン", '太': "タイ", '真': "ジェン", '最': "ツイ", '更': "ゴン", '都': "ドウ", '也': "イェ", '还': "ハイ",
	'就': "ジウ", '才': "ツァイ", '只': "ジー", '又': "ヨウ", '再': "ツァイ", '正': "ジョン", '已': "イー", '经': "ジン",
	'和': "ハー", '跟': "ゲン", '与': "ユー", '或': "フオ", '但': "ダン", '可': "カー", '以': "イー", '因': "イン",
	'为': "ウェイ", '所': "スオ", '如': "ルー", '果': "グオ", '虽': "スイ", '然': "ラン", '把': "バー", '被': "ベイ",
	'给': "ゲイ", '让': "ラン", '对': "ドゥイ", '从': "ツォン", '到': "ダオ", '向': "シャン", '比': "ビー", '像': "シャン",
	'谢': "シェ", '请': "チン", '问': "ウェン", '起': "チー", '关': "グワン", '系': "シー", '欢': "ホワン", '迎': "イン",
	'见': "ジェン", '早': "ツァオ", '晚': "ワン", '安': "アン", '午': "ウー", '拜': "バイ", '恭': "ゴン", '喜': "シー",
	'祝': "ジュー", '生': "ション", '快': "クワイ", '乐': "ラー", '加': "ジャー", '油': "ヨウ", '辛': "シン", '苦': "クー",
	'来': "ライ", '去': "チュー", '回': "ホイ", '走': "ツォウ", '跑': "パオ", '飞': "フェイ", '进': "ジン", '出': "チュー",
	'上': "シャン", '下': "シャー", '开': "カイ", '始': "シー", '结': "ジェ", '束': "シュー", '完': "ワン", '成': "チョン",
	'做': "ツォー", '作': "ツォー", '干': "ガン", '用': "ヨン", '看': "カン", '听': "ティン", '说': "シュオ", '讲': "ジャン",
	'读': "ドゥー", '写': "シェ", '唱': "チャン", '画': "ホワ", '吃': "チー", '喝': "ハー", '睡': "シュイ", '觉': "ジャオ",
	'玩': "ワン", '买': "マイ", '卖': "マイ", '找': "ジャオ", '拿': "ナー", '放': "ファン", '送': "ソン", '带': "ダイ",
	'想': "シャン", '要': "ヤオ", '会': "ホイ", '能': "ノン", '该': "ガイ", '应': "イン", '需': "シュー", '得': "ダー",
	'知': "ジー", '道': "ダオ", '懂': "ドン", '明': "ミン", '白': "バイ", '记': "ジー", '忘': "ワン", '爱': "アイ",
	'怕': "パー", '笑': "シャオ", '哭': "クー", '等': "ドン", '帮': "バン", '忙': "マン", '试': "シー", '测': "ツァー",
	'学': "シュエ", '习': "シー", '教': "ジャオ", '工': "ゴン", '休': "シウ", '息': "シー", '住': "ジュー", '坐': "ツォー",
	'站': "ジャン", '打': "ダー", '发': "ファー", '收': "ショウ", '选': "シュエン", '换': "ホワン", '改': "ガイ", '删': "シャン",
	'大': "ダー", '小': "シャオ", '多': "ドゥオ", '少': "シャオ", '高': "ガオ", '低': "ディー", '长': "チャン", '短': "ドゥワン",
	'新': "シン", '旧': "ジウ", '老': "ラオ", '慢': "マン", '冷': "ロン", '热': "ラー", '暖': "ヌワン", '凉': "リャン",
	'红': "ホン", '蓝': "ラン", '绿': "リュー", '黄': "ホワン", '黑': "ヘイ", '粉': "フェン", '紫': "ズ", '灰': "ホイ",
	'美': "メイ", '帅': "シュワイ", '漂': "ピャオ", '亮': "リャン", '棒': "バン", '赞': "ツァン", '酷': "クー", '强': "チャン",
	'坏': "ホワイ", '错': "ツォー", '难': "ナン", '易': "イー", '贵': "グイ", '便': "ピエン", '宜': "イー", '甜': "ティエン",
	'辣': "ラー", '酸': "スワン", '咸': "シェン", '香': "シャン", '饿': "アー", '饱': "バオ", '累': "レイ", '困': "クン",
	'今': "ジン", '天': "ティエン", '昨': "ツォー", '年': "ニエン", '月': "ユエ", '日': "リー", '号': "ハオ", '周': "ジョウ",
	'星': "シン", '期': "チー", '点': "ディエン", '分': "フェン", '秒': "ミャオ", '时': "シー", '间': "ジェン", '现': "シェン",
	'世': "シー", '界': "ジェ", '中': "ジョン", '国': "グオ", '文': "ウェン", '语': "ユー", '言': "イェン", '话': "ホワ",
	'字': "ズ", '词': "ツー", '句': "ジュー", '声': "ション", '音': "イン", '合': "ハー", '歌': "ガー", '曲': "チュー",
	'人': "レン", '家': "ジャー", '朋': "ポン", '友': "ヨウ", '爸': "バー", '妈': "マー", '哥': "ガー", '姐': "ジェ",
	'弟': "ディー", '妹': "メイ", '孩': "ハイ", '子': "ズ", '男': "ナン", '女': "ニュー", '师': "シー", '同': "トン",
	'心': "シン", '情': "チン", '气': "チー", '风': "フォン", '雨': "ユー", '雪': "シュエ", '云': "ユン", '晴': "チン",
	'山': "シャン", '水': "シュイ", '海': "ハイ", '河': "ハー", '花': "ホワ", '草': "ツァオ", '树': "シュー", '火': "フオ",
	'饭': "ファン", '菜': "ツァイ", '茶': "チャー", '酒': "ジウ", '肉': "ロウ", '面': "ミエン", '包': "バオ", '糖': "タン",
	'猫': "マオ", '狗': "ゴウ", '鸟': "ニャオ", '鱼': "ユー", '龙': "ロン", '虎': "フー", '兔': "トゥー", '熊': "ション",
	'电': "ディエン", '脑': "ナオ", '手': "ショウ", '机': "ジー", '网': "ワン", '络': "ルオ", '游': "ヨウ", '戏': "シー",
	'程': "チョン", '序': "シュー", '代': "ダイ", '码': "マー", '软': "ルワン", '件': "ジェン", '统': "トン",
	'书': "シュー", '本': "ベン", '笔': "ビー", '纸': "ジー", '钱': "チェン", '车': "チャー", '路': "ルー", '门': "メン",
	'房': "ファン", '店': "ディエン", '校': "シャオ", '城': "チョン", '市': "シー", '北': "ベイ", '京': "ジン", '东': "ドン",
	'西': "シー", '南': "ナン", '左': "ツォー", '右': "ヨウ", '前': "チェン", '后': "ホウ", '里': "リー", '外': "ワイ",
	'边': "ビエン", '个': "ガー", '些': "シェ", '种': "ジョン", '次': "ツー", '张': "ジャン", '条': "ティオ",
	'非': "フェイ", '常': "チャン", '功': "ゴン", '失': "シー", '败': "バイ", '误': "ウー", '题': "ティー", '事': "シー",
	'一': "イー", '二': "アール", '两': "リャン", '三': "サン", '四': "スー", '五': "ウー", '六': "リウ", '七': "チー",
	'八': "バー", '九': "ジウ", '十': "シー", '百': "バイ", '千': "チェン", '万': "ワン", '零': "リン", '几': "ジー",
	'春': "チュン", '夏': "シャー", '秋': "チウ", '冬': "ドン", '梦': "モン", '光': "グワン", '夜': "イェ", '空': "コン",
	'神': "シェン", '邪': "シェ", '重': "チョン", '财': "ツァイ", '番': "ファン", '组': "ズー", '节': "ジェ", '目': "ムー",
	'视': "シー", '频': "ピン", '播': "ボー", '录': "ルー", '制': "ジー", '输': "シュー", '入': "ルー",
	'确': "チュエ", '定': "ディン", '取': "チュー", '消': "シャオ", '保': "バオ", '存': "ツン", '印': "イン",
	'运': "ユン", '行': "シン", '版': "バン", '载': "ツァイ", '装': "ジュワン", '配': "ペイ", '置': "ジー",
	'名': "ミン", '称': "チョン", '列': "リエ", '表': "ビャオ", '库': "クー", '典': "ディエン", '支': "ジー", '持': "チー",
	'英': "イン", '简': "ジェン", '单': "ダン", '自': "ズー", '义': "イー",
	'感': "ガン", '众': "ジョン", '观': "グワン",
	'评': "ピン", '论': "ルン", '转': "ジュワン", '注': "ジュー", '藏': "ツァン",
	'使': "シー", '格': "ガー", '式': "シー", '服': "フー", '务': "ウー", '器': "チー", '接': "ジェ", '口': "コウ",
	'源': "ユエン", '免': "ミエン", '费': "フェイ", '全': "チュエン", '部': "ブー", '无': "ウー", '法': "ファー", '每': "メイ",
	'数': "シュー", '据': "ジュー", '模': "モー", '型': "シン", '效': "シャオ", '演': "イェン", '示': "シー", '默': "モー",
	'认': "レン", '参': "ツァン", '速': "スー", '度': "ドゥー", '调': "ティアオ", '整': "ジョン", '绪': "シュー", '导': "ダオ",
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
