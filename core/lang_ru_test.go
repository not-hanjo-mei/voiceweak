package syllafmt

import (
	"os"
	"testing"
)

func TestRussianWordToKatakana(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		// High-frequency dictionary hits (case-insensitive)
		{"Привет", "プリヴェート"},
		{"спасибо", "スパシーバ"},
		{"Хорошо", "ハラショー"},
		{"Здравствуйте", "ズドラーストヴイチェ"},
		{"что", "シュトー"},
		{"конечно", "カニェーシナ"},
		{"сегодня", "シヴォードニャ"},
		{"работа", "ラボータ"},

		// Explicit U+0301 stress triggers akan'e (unstressed о -> а) & bypasses dict
		{"молоко\u0301", "マラコー"},
		{"спаси\u0301бо", "スパシーバ"},
		{"за\u0301мок", "ザーマク"},
		{"замо\u0301к", "ザモーク"},

		// Automatic stress on ё (triggers unstressed о -> а)
		{"котёнок", "カテョーナク"},
		{"ёжик", "ヨージク"},

		// Word-final obstruent devoicing (non-dict words)
		{"лоб", "ロプ"},
		{"сапог", "サポク"},
		{"пруд", "プルト"},
		{"мороз", "モロス"},
		{"нож", "ノシュ"},

		// Regressive voicing assimilation (в is transparent!)
		{"вкус", "フクス"},
		{"сбор", "ズボル"},
		{"творог", "トヴォロク"},

		// Orthography rules: -тся/-ться, -ого, сч, silent clusters, -ый/-ий, geminates
		{"учится", "ウチツァ"},
		{"учиться", "ウチツァ"},
		{"синего", "シネヴォ"},
		{"строго", "ストロゴ"}, // exception: keeps /g/
		{"счёт", "シチョト"},
		{"честный", "チェスヌィー"},
		{"поздно", "ポズノ"},
		{"группа", "グルッパ"},
		{"анна", "アンナ"},
		{"белый", "ベリー"},
	}
	for _, tc := range cases {
		got := russianWordToKatakana(tc.in)
		if got != tc.want {
			t.Errorf("russianWordToKatakana(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestRussianMixedSentenceEndToEnd(t *testing.T) {
	dicDir, _, ok := LocateDicDir("")
	if !ok {
		t.Skip("MeCab dictionary not present")
	}
	if _, err := os.Stat("../重音テト.ovpk"); err != nil {
		t.Skip("重音テト.ovpk not present")
	}
	opts := DefaultSynthOptions()
	opts.VoicesDir = ".."
	opts.DicDir = dicDir
	if !opts.RussianKatakana {
		t.Fatal("DefaultSynthOptions should enable RussianKatakana by default")
	}
	lv, err := LoadVoiceWithOptions(opts, "Kasane Teto")
	if err != nil {
		t.Fatalf("LoadVoice: %v", err)
	}
	pcm, sr, err := lv.SynthesizeWithOptions("Привет! Это молоко\u0301 и кофе.", "", 100, 0, opts)
	if err != nil {
		t.Fatalf("SynthesizeWithOptions Russian: %v", err)
	}
	if sr != 48000 {
		t.Fatalf("sr=%d want 48000", sr)
	}
	assertValidPCM(t, "teto russian", pcm)
}
