package i18n

import "testing"

func TestLocaleDetectionAndEmotions(t *testing.T) {
	if Normalize("zh_CN.UTF-8") != ZH || Normalize("ja-JP") != JA || Normalize("en_US") != EN || Normalize("") != Auto {
		t.Fatalf("Normalize mismatch")
	}
	t.Setenv("VOICEWEAK_LANG", "zh_CN.UTF-8")
	if got := Resolve(Auto); got != ZH {
		t.Fatalf("expected ZH from VOICEWEAK_LANG, got %q", got)
	}
	if got := Get(ZH).EmotionName("teto-sweet"); got != "甜美" {
		t.Fatalf("ZH teto-sweet = %q", got)
	}
	if got := Get(JA).EmotionName("happy"); got != "うれしい" {
		t.Fatalf("JA happy = %q", got)
	}
	if got := Get(EN).EmotionName("custom-mood"); got != "Custom mood" {
		t.Fatalf("EN fallback = %q", got)
	}
}
