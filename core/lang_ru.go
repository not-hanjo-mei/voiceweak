package syllafmt

// lang_ru.go — pure-Go Russian (Cyrillic) -> Japanese katakana G2P with:
//   - High-frequency word override table (stress, akan'e/ikan'e, irregular reads)
//   - Explicit stress support via combining acute accent (U+0301, e.g. молоко́)
//     and automatic stress on ё (triggers unstressed о -> а reduction)
//   - Context-aware orthography rules: -тся/-ться, genitive -ого/-его, сч/зч/жч,
//     silent cluster simplification (стн/здн/лнц/рдц/вств/стл), word-final
//     obstruent devoicing, and regressive voicing assimilation (with transparent в).

import "strings"

const combiningAcute = '\u0301'

func isRussianLetterRune(r rune) bool {
	return (r >= 'А' && r <= 'я') || r == 'Ё' || r == 'ё'
}

func isRussianWordMorph(s string) bool {
	if s == "" {
		return false
	}
	hasLetter := false
	for _, r := range s {
		if isRussianLetterRune(r) {
			hasLetter = true
		} else if r != combiningAcute {
			return false
		}
	}
	return hasLetter
}

func isCombiningAcuteOnly(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r != combiningAcute {
			return false
		}
	}
	return true
}

func toLowerRussian(r rune) rune {
	if r >= 'А' && r <= 'Я' {
		return r + ('а' - 'А')
	}
	if r == 'Ё' {
		return 'ё'
	}
	return r
}

func isRuVowel(r rune) bool {
	switch r {
	case 'а', 'о', 'у', 'ы', 'э', 'я', 'ё', 'ю', 'е', 'и':
		return true
	}
	return false
}

func isRuSoftVowel(r rune) bool {
	switch r {
	case 'я', 'ё', 'ю', 'е', 'и':
		return true
	}
	return false
}

// High-frequency Russian words with authentic stress, akan'e (unstressed о->а),
// and irregular consonant pronunciations (e.g. что->シュトー, конечно->カニェーシナ).
// Bypassed when the input explicitly specifies stress with U+0301 (e.g. за́мок vs замо́к).
var commonRuKata = map[string]string{
	// Greetings, politeness, conversational essentials
	"привет":       "プリヴェート",
	"здравствуй":   "ズドラーストヴイ",
	"здравствуйте": "ズドラーストヴイチェ",
	"доброе":       "ドーブラエ",
	"добрый":       "ドーブリー",
	"доброго":      "ドーブラヴァ",
	"добрая":       "ドーブラヤ",
	"доброй":       "ドーブライ",
	"утро":         "ウートラ",
	"утром":        "ウートラム",
	"день":         "デーニ",
	"днём":         "ドニョーム",
	"вечер":        "ヴェーチェル",
	"вечером":      "ヴェーチェラム",
	"ночь":         "ノーチ",
	"ночи":         "ノーチ",
	"пока":         "パカー",
	"свидания":     "スヴィダーニヤ",
	"прощай":       "プラシチャイ",
	"прощайте":     "プラシチャイテ",
	"спасибо":      "スパシーバ",
	"пожалуйста":   "パジャールスタ",
	"извини":       "イズヴィニー",
	"извините":     "イズヴィニーテ",
	"прости":       "プラスティー",
	"простите":     "プラスティーテ",
	"хорошо":       "ハラショー",
	"отлично":      "アトリーチナ",
	"прекрасно":    "プリクラースナ",
	"замечательно": "ザミチャーテリナ",
	"нормально":    "ナルマーリナ",
	"плохо":        "プローハ",
	"конечно":      "カニェーシナ",
	"наверное":     "ナヴェールナエ",
	"может":        "モージェト",
	"ладно":        "ラードナ",
	"давай":        "ダヴァイ",
	"давайте":      "ダヴァイテ",
	"правда":       "プラーヴダ",
	"точно":        "トーチナ",
	"ясно":         "ヤースナ",
	"понятно":      "パニャートナ",
	"ура":          "ウラー",
	"ого":          "アゴー",
	"алло":         "アロー",
	"спокойной":    "スパコーイナイ",
	"удачи":        "ウダーチ",
	"поздравляю":   "パズドラヴリャーユ",

	// Pronouns, particles, conjunctions, question words
	"я":       "ヤー",
	"ты":      "ティ",
	"он":      "オン",
	"она":     "アナー",
	"оно":     "アノー",
	"мы":      "ムィ",
	"вы":      "ヴィ",
	"они":     "アニー",
	"меня":    "ミニャー",
	"мне":     "ムニェ",
	"мной":    "ムノイ",
	"тебя":    "チビャー",
	"тебе":    "チベー",
	"тобой":   "タボイ",
	"его":     "イヴォー",
	"ему":     "イムー",
	"её":      "イヨー",
	"ей":      "イェイ",
	"нас":     "ナス",
	"нам":     "ナム",
	"вас":     "ヴァス",
	"вам":     "ヴァム",
	"их":      "イフ",
	"им":      "イム",
	"себя":    "シビャー",
	"себе":    "シベー",
	"мой":     "モイ",
	"моя":     "マヤー",
	"моё":     "マヨー",
	"мои":     "マイー",
	"твой":    "トヴォイ",
	"твоя":    "トヴァヤー",
	"твоё":    "トヴァヨー",
	"наш":     "ナシュ",
	"наша":    "ナーシャ",
	"ваш":     "ヴァシュ",
	"ваша":    "ヴァーシャ",
	"это":     "エータ",
	"этот":    "エータト",
	"эта":     "エータ",
	"эти":     "エーティ",
	"этого":   "エータヴァ",
	"этом":    "エータム",
	"тот":     "トト",
	"та":      "ター",
	"то":      "トー",
	"те":      "テー",
	"того":    "タヴォー",
	"все":     "フセー",
	"всё":     "フショー",
	"всего":   "フシヴォー",
	"всегда":  "フシグダー",
	"весь":    "ヴェーシ",
	"вся":     "フシャ",
	"да":      "ダー",
	"нет":     "ニェット",
	"не":      "ニェ",
	"ни":      "ニ",
	"но":      "ノー",
	"и":       "イ",
	"а":       "アー",
	"или":     "イーリ",
	"если":    "イェースリ",
	"что":     "シュトー",
	"чтобы":   "シュトービ",
	"чего":    "チヴォー",
	"чему":    "チムー",
	"чем":     "チェーム",
	"кто":     "クトー",
	"кого":    "カヴォー",
	"кому":    "カムー",
	"как":     "カク",
	"какой":   "カコイ",
	"какая":   "カカーヤ",
	"какое":   "カコーエ",
	"какие":   "カキーエ",
	"где":     "グデー",
	"куда":    "クダー",
	"откуда":  "アトクーダ",
	"когда":   "カグダー",
	"почему":  "パチムー",
	"потому":  "パタムー",
	"зачем":   "ザチェーム",
	"сколько": "スコーリカ",
	"здесь":   "ズデーシ",
	"тут":     "トゥート",
	"там":     "タム",
	"тоже":    "トージェ",
	"так":     "タク",
	"также":   "タークジェ",
	"уже":     "ウジェー",
	"ещё":     "イシチョー",
	"очень":   "オーチェニ",
	"только":  "トーリカ",
	"просто":  "プロースタ",
	"прямо":   "プリャーマ",
	"совсем":  "サフセーム",
	"почти":   "パチティー",
	"вообще":  "ヴァプシチェー",
	"теперь":  "チペーリ",
	"сейчас":  "シチャース",
	"потом":   "パトム",
	"сразу":   "スラーズ",
	"скоро":   "スコーラ",
	"давно":   "ダヴノー",
	"никогда": "ニカグダー",
	"иногда":  "イナグダー",
	"обычно":  "アビーチナ",
	"часто":   "チャースタ",
	"вместе":  "ヴメーステ",
	"дома":    "ドーマ",
	"домой":   "ダモイ",
	"надо":    "ナーダ",
	"нужно":   "ヌージュナ",
	"можно":   "モージュナ",
	"нельзя":  "ニリジャー",
	"много":   "ムノーガ",
	"немного": "ニムノーガ",
	"мало":    "マーラ",
	"больше":  "ボーリシェ",
	"меньше":  "メーニシェ",
	"лучше":   "ルーチシェ",
	"хуже":    "フージェ",
	"рядом":   "リャーダム",
	"около":   "オーカラ",
	"через":   "チェーリス",
	"после":   "ポースレ",
	"перед":   "ペーレト",
	"между":   "メージュドゥ",
	"без":     "ベス",
	"для":     "ドリャ",
	"под":     "パト",
	"над":     "ナト",
	"про":     "プラ",
	"при":     "プリ",
	"до":      "ダ",
	"по":      "パ",
	"со":      "サ",
	"во":      "ヴァ",
	"от":      "アト",
	"из":      "イズ",
	"на":      "ナ",
	"за":      "ザ",
	"о":       "ア",
	"об":      "アプ",
	"у":       "ウ",
	"в":       "ヴ",
	"с":       "ス",
	"к":       "ク",

	// Time & everyday nouns
	"сегодня":  "シヴォードニャ",
	"завтра":   "ザーフトラ",
	"вчера":    "フチラー",
	"время":    "ヴレーミャ",
	"год":      "ゴート",
	"года":     "ゴーダ",
	"лет":      "レート",
	"месяц":    "メーシャツ",
	"неделя":   "ニデーリャ",
	"час":      "チャース",
	"минута":   "ミヌータ",
	"секунда":  "シクーンダ",
	"дела":     "デラー",
	"дело":     "デーラ",
	"жизнь":    "ジーズニ",
	"мир":      "ミール",
	"человек":  "チラヴェーク",
	"люди":     "リューディ",
	"друг":     "ドルーク",
	"друзья":   "ドルジヤー",
	"подруга":  "パドルーガ",
	"товарищ":  "タヴァーリシチ",
	"семья":    "シミヤー",
	"мама":     "マーマ",
	"папа":     "パーパ",
	"брат":     "ブラート",
	"сестра":   "シストラー",
	"дом":      "ドーム",
	"город":    "ゴーラト",
	"страна":   "ストラナー",
	"россия":   "ラシーヤ",
	"москва":   "マスクヴァー",
	"япония":   "ヤポーニヤ",
	"токио":    "トーキオ",
	"китай":    "キタイ",
	"язык":     "ヤズィーク",
	"слово":    "スローヴァ",
	"голос":    "ゴーラス",
	"песня":    "ペースニャ",
	"музыка":   "ムーズィカ",
	"книга":    "クニーガ",
	"школа":    "シュコーラ",
	"работа":   "ラボータ",
	"погода":   "パゴーダ",
	"солнце":   "ソンツェ",
	"дождь":    "ドーシチ",
	"снег":     "スニェーク",
	"небо":     "ニェーバ",
	"море":     "モーレ",
	"вода":     "ヴァダー",
	"молоко":   "マラコー",
	"чай":      "チャイ",
	"кофе":     "コーフェ",
	"хлеб":     "フレプ",
	"яблоко":   "ヤーブラカ",
	"кот":      "コート",
	"кошка":    "コーシュカ",
	"собака":   "サバーカ",
	"сердце":   "セールツェ",
	"любовь":   "リュボーフィ",
	"счастье":  "シチャースチエ",
	"секрет":   "シクレート",
	"история":  "イストーリヤ",
	"вопрос":   "ヴァプロース",
	"ответ":    "アトヴェート",
	"спать":    "スパーティ",
	"девочка":  "デーヴァチカ",
	"мальчик":  "マーリチク",
	"мужчина":  "ムシチーナ",
	"женщина":  "ジェーンシチナ",
	"деньги":   "デーニギ",
	"имя":      "イーミャ",
	"принцесса": "プリンツェーサ",

	// Common adjectives
	"большой":    "バリショイ",
	"большая":    "バリシャーヤ",
	"большое":    "バリショーエ",
	"большие":    "バリシーエ",
	"маленький":  "マーレニキー",
	"хороший":    "ハローシー",
	"хорошая":    "ハローシャヤ",
	"хорошее":    "ハローシェエ",
	"плохой":     "プラホイ",
	"новый":      "ノーヴィー",
	"новая":      "ノーヴァヤ",
	"новое":      "ノーヴァエ",
	"нового":     "ノーヴァヴァ",
	"старый":     "スターリー",
	"красивый":   "クラスィーヴィー",
	"красивая":   "クラスィーヴァヤ",
	"милый":      "ミーリー",
	"милая":      "ミーラヤ",
	"русский":    "ルースキー",
	"русски":     "ルースキ",
	"японский":   "ヤポーンスキー",
	"английский": "アングリースキー",
	"интересно":  "インテレースナ",
	"интересный": "インテレースニー",
	"скучно":     "スクーシナ",
	"грустно":    "グルースナ",
	"весело":     "ヴェーセラ",
	"счастливый": "シチャスリーヴィー",
	"тёплый":     "チョープリー",
	"холодно":    "ホーラドナ",
	"холодный":   "ハロードニー",
	"вкусный":    "フクースニー",
	"вкусно":     "フクースナ",
	"главный":    "グラーヴニー",
	"важно":      "ヴァージュナ",
	"тихо":       "ティーハ",
	"быстро":     "ビーストラ",
	"медленно":   "メードレンナ",
	"дорого":     "ドーラガ",
	"дорогой":    "ダラゴイ",
	"дорогая":    "ダラガーヤ",

	// Common verbs
	"быть":     "ビーティ",
	"есть":     "イェースティ",
	"был":      "ビール",
	"была":     "ビラー",
	"было":     "ビーラ",
	"были":     "ビーリ",
	"буду":     "ブードゥ",
	"будет":    "ブーデト",
	"будем":    "ブーデム",
	"знать":    "ズナーティ",
	"знаю":     "ズナーユ",
	"знаешь":   "ズナーエシュ",
	"знает":    "ズナーエト",
	"понимаю":  "パニマーユ",
	"понимаешь": "パニマーエシュ",
	"люблю":    "リュブリュー",
	"любишь":   "リュービシュ",
	"любит":    "リュービト",
	"нравится": "ンラーヴィツァ",
	"хочу":     "ハチュー",
	"хочешь":   "ホーチェシュ",
	"хочет":    "ホーチェト",
	"могу":     "マグー",
	"можешь":   "モージェシュ",
	"делать":   "デーラティ",
	"делаю":    "デーラユ",
	"делаешь":  "デーラエシュ",
	"сделать":  "ズデーラティ",
	"сказать":  "スカザーティ",
	"говорю":   "ガヴァリュー",
	"говорит":  "ガヴァリート",
	"говорить": "ガヴァリーティ",
	"слушай":   "スルーシャイ",
	"слушаю":   "スルーシャユ",
	"смотри":   "スマトリー",
	"вижу":     "ヴィージュ",
	"думаю":    "ドゥーマユ",
	"думаешь":  "ドゥーマエシュ",
	"иду":      "イドゥー",
	"иди":      "イディー",
	"идти":     "イッティー",
	"пойдём":   "パイジョーム",
	"ждать":    "ジュダーティ",
	"жду":      "ジュドゥー",
	"подожди":  "パダジュディー",
	"помоги":   "パマギー",
	"помогите": "パマギーテ",
	"зовут":    "ザヴート",
	"живу":     "ジヴー",
	"работать": "ラボータティ",
	"играть":   "イグラーティ",
	"читать":   "チターティ",
	"писать":   "ピサーティ",
	"пить":     "ピーティ",
	"петь":     "ペーティ",
	"помню":    "ポームニュ",
	"забыл":    "ザビール",
	"забыла":   "ザビーラ",

	// Numbers
	"ноль":   "ノーリ",
	"один":   "アディーン",
	"одна":   "アドナー",
	"два":    "ドヴァー",
	"две":    "ドヴェー",
	"три":    "トリー",
	"четыре": "チティーレ",
	"пять":   "ピャーティ",
	"шесть":  "シェースティ",
	"семь":   "セーム",
	"восемь": "ヴォーセム",
	"девять": "デーヴィティ",
	"десять": "デーシャティ",
	"сто":    "ストー",
	"тысяча": "ティーシャチャ",
}

// Words ending in -ого/-его whose г is pronounced /g/, not genitive /v/.
var ruOgoExceptions = map[string]bool{
	"много":   true,
	"немного": true,
	"строго":  true,
	"дорого":  true,
	"убого":   true,
	"лого":    true,
	"полого":  true,
}

func ruDevoice(r rune) (rune, bool) {
	switch r {
	case 'б':
		return 'п', true
	case 'в':
		return 'ф', true
	case 'г':
		return 'к', true
	case 'д':
		return 'т', true
	case 'ж':
		return 'ш', true
	case 'з':
		return 'с', true
	}
	return r, false
}

func ruVoice(r rune) (rune, bool) {
	switch r {
	case 'п':
		return 'б', true
	case 'ф':
		return 'в', true
	case 'к':
		return 'г', true
	case 'т':
		return 'д', true
	case 'ш':
		return 'ж', true
	case 'с':
		return 'з', true
	}
	return r, false
}

func isRuVoicelessObstruent(r rune) bool {
	switch r {
	case 'п', 'ф', 'к', 'т', 'ш', 'с', 'х', 'ц', 'ч', 'щ':
		return true
	}
	return false
}

// isRuVoicingTrigger returns true for voiced obstruents that trigger regressive
// voicing assimilation (in Russian, в is famously transparent and excluded).
func isRuVoicingTrigger(r rune) bool {
	switch r {
	case 'б', 'г', 'д', 'ж', 'з':
		return true
	}
	return false
}

func canRuGeminate(r rune) bool {
	switch r {
	case 'п', 'т', 'к', 'ф', 'с', 'ш', 'ц', 'ч':
		return true
	}
	return false
}

func ruStandaloneVowel(r rune) string {
	switch r {
	case 'а':
		return "ア"
	case 'о':
		return "オ"
	case 'у':
		return "ウ"
	case 'ы':
		return "イ"
	case 'э':
		return "エ"
	case 'и':
		return "イ"
	case 'я':
		return "ヤ"
	case 'ё':
		return "ヨ"
	case 'ю':
		return "ユ"
	case 'е':
		return "イェ"
	}
	return ""
}

// ruCV maps a Russian consonant + following vowel into katakana supported by
// kataDigraph / kataMono in frontend.go.
func ruCV(c, v rune) string {
	// Always-hard consonants: ж, ш, ц (ignore palatalization of и/е/ё/я/ю).
	switch c {
	case 'ж':
		switch v {
		case 'а', 'я':
			return "ジャ"
		case 'о', 'ё':
			return "ジョ"
		case 'у', 'ю':
			return "ジュ"
		case 'и', 'ы':
			return "ジ"
		case 'е', 'э':
			return "ジェ"
		}
	case 'ш':
		switch v {
		case 'а', 'я':
			return "シャ"
		case 'о', 'ё':
			return "ショ"
		case 'у', 'ю':
			return "シュ"
		case 'и', 'ы':
			return "シ"
		case 'е', 'э':
			return "シェ"
		}
	case 'ц':
		switch v {
		case 'а', 'я':
			return "ツァ"
		case 'о', 'ё':
			return "ツォ"
		case 'у', 'ю':
			return "ツ"
		case 'и', 'ы':
			return "ツィ"
		case 'е', 'э':
			return "ツェ"
		}
	// Always-soft consonants: ч, щ.
	case 'ч':
		switch v {
		case 'а', 'я':
			return "チャ"
		case 'о', 'ё':
			return "チョ"
		case 'у', 'ю':
			return "チュ"
		case 'и', 'ы':
			return "チ"
		case 'е', 'э':
			return "チェ"
		}
	case 'щ':
		switch v {
		case 'а', 'я':
			return "シチャ"
		case 'о', 'ё':
			return "シチョ"
		case 'у', 'ю':
			return "シチュ"
		case 'и', 'ы':
			return "シチ"
		case 'е', 'э':
			return "シチェ"
		}
	}

	// Palatalizable consonants: [а, о, у, ы, э, я, ё, ю, и, е]
	var row [10]string
	switch c {
	case 'б':
		row = [10]string{"バ", "ボ", "ブ", "ビ", "ベ", "ビャ", "ビョ", "ビュ", "ビ", "ベ"}
	case 'п':
		row = [10]string{"パ", "ポ", "プ", "ピ", "ペ", "ピャ", "ピョ", "ピュ", "ピ", "ペ"}
	case 'в':
		row = [10]string{"ヴァ", "ヴォ", "ヴ", "ヴィ", "ヴェ", "ヴャ", "ヴョ", "ヴュ", "ヴィ", "ヴェ"}
	case 'ф':
		row = [10]string{"ファ", "フォ", "フ", "フィ", "フェ", "フィヤ", "フィヨ", "フュ", "フィ", "フェ"}
	case 'г':
		row = [10]string{"ガ", "ゴ", "グ", "ギ", "ゲ", "ギャ", "ギョ", "ギュ", "ギ", "ゲ"}
	case 'к':
		row = [10]string{"カ", "コ", "ク", "キ", "ケ", "キャ", "キョ", "キュ", "キ", "ケ"}
	case 'д':
		row = [10]string{"ダ", "ド", "ドゥ", "ディ", "デ", "デャ", "デョ", "デュ", "ディ", "デ"}
	case 'т':
		row = [10]string{"タ", "ト", "トゥ", "ティ", "テ", "テャ", "テョ", "テュ", "ティ", "テ"}
	case 'з':
		row = [10]string{"ザ", "ゾ", "ズ", "ズィ", "ゼ", "ジャ", "ジョ", "ジュ", "ジ", "ゼ"}
	case 'с':
		row = [10]string{"サ", "ソ", "ス", "スィ", "セ", "シャ", "ショ", "シュ", "シ", "セ"}
	case 'л', 'р':
		row = [10]string{"ラ", "ロ", "ル", "リ", "レ", "リャ", "リョ", "リュ", "リ", "レ"}
	case 'м':
		row = [10]string{"マ", "モ", "ム", "ミ", "メ", "ミャ", "ミョ", "ミュ", "ミ", "メ"}
	case 'н':
		row = [10]string{"ナ", "ノ", "ヌ", "ヌィ", "ネ", "ニャ", "ニョ", "ニュ", "ニ", "ネ"}
	case 'х':
		row = [10]string{"ハ", "ホ", "フ", "ヒ", "ヘ", "ヒャ", "ヒョ", "ヒュ", "ヒ", "ヘ"}
	default:
		return ruStandaloneVowel(v)
	}
	switch v {
	case 'а':
		return row[0]
	case 'о':
		return row[1]
	case 'у':
		return row[2]
	case 'ы':
		return row[3]
	case 'э':
		return row[4]
	case 'я':
		return row[5]
	case 'ё':
		return row[6]
	case 'ю':
		return row[7]
	case 'и':
		return row[8]
	case 'е':
		return row[9]
	}
	return ""
}

func ruCodaConsonant(c rune, soft bool) string {
	if soft {
		switch c {
		case 'т', 'д':
			return "ティ"
		case 'л', 'р':
			return "リ"
		case 'н':
			return "ニ"
		case 'с':
			return "シ"
		case 'з':
			return "ジ"
		case 'п':
			return "ピ"
		case 'б':
			return "ビ"
		case 'ф':
			return "フィ"
		case 'в':
			return "ヴィ"
		case 'м':
			return "ミ"
		}
	}
	switch c {
	case 'б':
		return "ブ"
	case 'п':
		return "プ"
	case 'в':
		return "ヴ"
	case 'ф':
		return "フ"
	case 'г':
		return "グ"
	case 'к':
		return "ク"
	case 'д':
		return "ド"
	case 'т':
		return "ト"
	case 'з':
		return "ズ"
	case 'с':
		return "ス"
	case 'ж':
		return "ジュ"
	case 'ш':
		return "シュ"
	case 'щ':
		return "シチ"
	case 'ч':
		return "チ"
	case 'ц':
		return "ツ"
	case 'л', 'р':
		return "ル"
	case 'м':
		return "ム"
	case 'н':
		return "ン"
	case 'х':
		return "フ"
	case 'й':
		return "イ"
	}
	return ""
}

// russianWordToKatakana converts a single Russian Cyrillic word (optionally
// carrying a combining acute stress mark U+0301) into approximate Japanese
// katakana readings.
func russianWordToKatakana(word string) string {
	var rs []rune
	explicitStress := -1
	yoStress := -1
	for _, r := range word {
		if r == combiningAcute {
			if len(rs) > 0 && isRuVowel(rs[len(rs)-1]) {
				explicitStress = len(rs) - 1
			}
			continue
		}
		if !isRussianLetterRune(r) {
			continue
		}
		lr := toLowerRussian(r)
		if lr == 'ё' {
			yoStress = len(rs)
		}
		rs = append(rs, lr)
	}
	if len(rs) == 0 {
		return ""
	}
	plain := string(rs)
	// Use high-frequency dictionary unless user explicitly marked stress (e.g. за́мок vs замо́к).
	if explicitStress < 0 {
		if k, ok := commonRuKata[plain]; ok {
			return k
		}
	}

	stressIdx := explicitStress
	if stressIdx < 0 {
		stressIdx = yoStress
	}

	// Track per-rune stress flag across orthographic rewrites.
	type cell struct {
		r        rune
		stressed bool
	}
	cs := make([]cell, len(rs))
	for i, r := range rs {
		cs[i] = cell{r: r, stressed: i == stressIdx}
	}
	hasKnownStress := stressIdx >= 0

	// 1) Genitive -ого / -его -> -ово / -ево (for words >= 4 letters outside exceptions).
	if len(cs) >= 4 && !ruOgoExceptions[plain] {
		n := len(cs)
		if (cs[n-3].r == 'о' || cs[n-3].r == 'е') && cs[n-2].r == 'г' && cs[n-1].r == 'о' {
			cs[n-2].r = 'в'
		}
	}

	// 2) Reflexive verb ending -ться / -тся -> -ца.
	if n := len(cs); n >= 4 && cs[n-4].r == 'т' && cs[n-3].r == 'ь' && cs[n-2].r == 'с' && cs[n-1].r == 'я' {
		st := cs[n-1].stressed
		cs = append(cs[:n-4], cell{r: 'ц'}, cell{r: 'а', stressed: st})
	} else if n := len(cs); n >= 3 && cs[n-3].r == 'т' && cs[n-2].r == 'с' && cs[n-1].r == 'я' {
		st := cs[n-1].stressed
		cs = append(cs[:n-3], cell{r: 'ц'}, cell{r: 'а', stressed: st})
	}

	// 3) Cluster simplifications & digraph assimilations.
	matchAt := func(arr []cell, i int, pat string) bool {
		pr := []rune(pat)
		if i+len(pr) > len(arr) {
			return false
		}
		for k, p := range pr {
			if arr[i+k].r != p {
				return false
			}
		}
		return true
	}
	var rw []cell
	for i := 0; i < len(cs); {
		switch {
		case matchAt(cs, i, "вств"):
			rw = append(rw, cs[i+1], cs[i+2], cs[i+3])
			i += 4
		case matchAt(cs, i, "стн"):
			rw = append(rw, cs[i], cs[i+2])
			i += 3
		case matchAt(cs, i, "здн"):
			rw = append(rw, cs[i], cs[i+2])
			i += 3
		case matchAt(cs, i, "стл"):
			rw = append(rw, cs[i], cs[i+2])
			i += 3
		case matchAt(cs, i, "лнц"):
			rw = append(rw, cs[i+1], cs[i+2])
			i += 3
		case matchAt(cs, i, "рдц"):
			rw = append(rw, cs[i], cs[i+2])
			i += 3
		case matchAt(cs, i, "сч"), matchAt(cs, i, "зч"), matchAt(cs, i, "жч"):
			rw = append(rw, cell{r: 'щ'})
			i += 2
		case matchAt(cs, i, "тс"), matchAt(cs, i, "дс"):
			rw = append(rw, cell{r: 'ц'})
			i += 2
		default:
			rw = append(rw, cs[i])
			i++
		}
	}
	cs = rw

	// 4) Unstressed vowel reduction (akan'e: о -> а) when stress is known (U+0301 or ё).
	nVowels := 0
	for _, c := range cs {
		if isRuVowel(c.r) {
			nVowels++
		}
	}
	if hasKnownStress {
		for i := range cs {
			if cs[i].r == 'о' && !cs[i].stressed {
				cs[i].r = 'а'
			}
		}
	}

	// 5) Word-final obstruent devoicing (including before trailing ь).
	if len(cs) > 0 {
		last := len(cs) - 1
		if cs[last].r == 'ь' && last > 0 {
			last--
		}
		if dv, ok := ruDevoice(cs[last].r); ok {
			cs[last].r = dv
		}
	}

	// 6) Regressive voicing assimilation across obstruent clusters (skipping ь).
	for i := len(cs) - 2; i >= 0; i-- {
		next := i + 1
		if cs[next].r == 'ь' && next+1 < len(cs) {
			next++
		}
		nr := cs[next].r
		if isRuVoicelessObstruent(nr) {
			if dv, ok := ruDevoice(cs[i].r); ok {
				cs[i].r = dv
			}
		} else if isRuVoicingTrigger(nr) {
			if vv, ok := ruVoice(cs[i].r); ok {
				cs[i].r = vv
			}
		}
	}

	// 7) Transliterate cells into katakana.
	var out strings.Builder
	shouldLengthen := func(vIdx int) bool {
		if !cs[vIdx].stressed || nVowels < 2 {
			return false
		}
		if vIdx+1 < len(cs) {
			nr := cs[vIdx+1].r
			if nr == 'й' || isRuVowel(nr) {
				return false
			}
			if vIdx+2 < len(cs) && cs[vIdx+2].r == nr && canRuGeminate(nr) {
				return false
			}
		}
		return true
	}

	n := len(cs)
	for i := 0; i < n; {
		c := cs[i]
		if c.r == 'ь' || c.r == 'ъ' {
			i++
			continue
		}
		if c.r == 'й' {
			out.WriteString("イ")
			i++
			continue
		}
		if isRuVowel(c.r) {
			// -ый / -ий at word end -> イー
			if (c.r == 'ы' || c.r == 'и') && i+1 == n-1 && cs[i+1].r == 'й' {
				out.WriteString("イー")
				i += 2
				continue
			}
			out.WriteString(ruStandaloneVowel(c.r))
			if shouldLengthen(i) {
				out.WriteRune('ー')
			}
			i++
			continue
		}

		// Consonant: handle double consonants.
		if i+1 < n && cs[i+1].r == c.r {
			if canRuGeminate(c.r) && i > 0 && isRuVowel(cs[i-1].r) && i+2 < n && isRuVowel(cs[i+2].r) {
				out.WriteRune('ッ')
				i++
				continue
			}
			// Collapse non-geminate doubles before consonants or word-end (keep нн -> ン+ナ).
			if c.r != 'н' {
				i++
				continue
			}
		}

		// Consonant + vowel.
		if i+1 < n && isRuVowel(cs[i+1].r) {
			v := cs[i+1]
			// Adjective endings -ый / -ий at word end: merge й into ー.
			if (v.r == 'ы' || v.r == 'и') && i+2 == n-1 && cs[i+2].r == 'й' {
				out.WriteString(ruCV(c.r, v.r))
				out.WriteRune('ー')
				i += 3
				continue
			}
			out.WriteString(ruCV(c.r, v.r))
			if shouldLengthen(i + 1) {
				out.WriteRune('ー')
			}
			i += 2
			continue
		}

		// Consonant + ь (+ optional vowel).
		if i+1 < n && cs[i+1].r == 'ь' {
			if i+2 < n && isRuVowel(cs[i+2].r) && isRuSoftVowel(cs[i+2].r) {
				// e.g. друзья, семья, счастье -> soft consonant + standalone iotated vowel
				if c.r == 'л' || c.r == 'р' || c.r == 'н' || c.r == 'м' || c.r == 'с' || c.r == 'з' || c.r == 'т' || c.r == 'д' || c.r == 'в' || c.r == 'б' || c.r == 'п' {
					out.WriteString(ruCodaConsonant(c.r, true))
					i += 2
					continue
				}
			}
			// Pre-consonantal нь sounds closer to ン than ニ in clusters (e.g. деньги -> デニギ ok, июнь -> イユーニ).
			out.WriteString(ruCodaConsonant(c.r, true))
			i += 2
			continue
		}

		// Consonant + ъ (always hard separation).
		if i+1 < n && cs[i+1].r == 'ъ' {
			out.WriteString(ruCodaConsonant(c.r, false))
			i += 2
			continue
		}

		// Bare coda / cluster consonant.
		out.WriteString(ruCodaConsonant(c.r, false))
		i++
	}
	return out.String()
}
