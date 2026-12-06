package i18n

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestLocaleDetectionAndEmotions(t *testing.T) {
	cases := map[string]Lang{
		"":              Auto,
		"auto":          Auto,
		"system":        Auto,
		"zh":            ZH,
		"zh_CN.UTF-8":   ZH,
		"zh-SG":         ZH,
		"zh-Hans":       ZH,
		"zh-Hans-CN":    ZH,
		"zh-TW":         ZHT,
		"zh_TW.UTF-8":   ZHT,
		"zh-HK":         ZHT,
		"zh_HK.UTF-8":   ZHT,
		"zh-MO":         ZHT,
		"zh-Hant":       ZHT,
		"zh-Hant-TW":    ZHT,
		"zh-Hant-HK":    ZHT,
		"zh-cht":        ZHT,
		"zht":           ZHT,
		"ja-JP":         JA,
		"en_US":         EN,
		"fr-FR":         Auto,
	}
	for raw, want := range cases {
		if got := Normalize(raw); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", raw, got, want)
		}
	}

	t.Setenv("VOICEWEAK_LANG", "zh_CN.UTF-8")
	if got := Resolve(Auto); got != ZH {
		t.Fatalf("expected ZH from VOICEWEAK_LANG, got %q", got)
	}
	t.Setenv("VOICEWEAK_LANG", "zh_TW.UTF-8")
	if got := Resolve(Auto); got != ZHT {
		t.Fatalf("expected ZHT from VOICEWEAK_LANG, got %q", got)
	}
	t.Setenv("VOICEWEAK_LANG", "")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "")
	t.Setenv("LANGUAGE", "C:zh_HK:en_US")
	if got := Resolve(Auto); got != ZHT {
		t.Fatalf("expected ZHT from LANGUAGE fallback chain, got %q", got)
	}

	// Cycle order: Auto -> ZH -> ZHT -> JA -> EN -> Auto.
	seq := []Lang{Auto, ZH, ZHT, JA, EN, Auto}
	for i := 0; i < len(seq)-1; i++ {
		if got := Next(seq[i]); got != seq[i+1] {
			t.Fatalf("Next(%q) = %q, want %q", seq[i], got, seq[i+1])
		}
	}
	if len(Get(ZHT).LangButtonLabels()) != len(AllOptions) {
		t.Fatalf("LangButtonLabels len %d != AllOptions len %d", len(Get(ZHT).LangButtonLabels()), len(AllOptions))
	}

	if got := Get(ZH).EmotionName("anybank-sweet"); got != "甜美" {
		t.Fatalf("ZH anybank-sweet = %q", got)
	}
	if got := Get(ZH).EmotionName("other-low-key"); got != "低沉" {
		t.Fatalf("ZH other-low-key = %q", got)
	}
	if got := Get(ZHT).EmotionName("happy"); got != "開心" {
		t.Fatalf("ZHT happy = %q", got)
	}
	if got := Get(ZHT).EmotionName("voice-overactive"); got != "元氣" {
		t.Fatalf("ZHT voice-overactive = %q", got)
	}
	if got := Get(JA).EmotionName("happy"); got != "うれしい" {
		t.Fatalf("JA happy = %q", got)
	}
	if got := Get(EN).EmotionName("custom-mood"); got != "Custom mood" {
		t.Fatalf("EN fallback = %q", got)
	}
}

func TestAllCatalogsCompleteAndFormatSafe(t *testing.T) {
	catalogs := []*Catalog{&catEN, &catZH, &catZHT, &catJA}
	for _, cat := range catalogs {
		v := reflect.ValueOf(*cat)
		typ := v.Type()
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			if !f.IsExported() || f.Type.Kind() != reflect.String {
				continue
			}
			if v.Field(i).String() == "" {
				t.Errorf("catalog %q has empty field %s", cat.Code, f.Name)
			}
		}
		if len(cat.emotionMap) != len(catEN.emotionMap) {
			t.Errorf("catalog %q emotionMap has %d keys, want %d", cat.Code, len(cat.emotionMap), len(catEN.emotionMap))
		}
		for k := range catEN.emotionMap {
			if cat.emotionMap[k] == "" {
				t.Errorf("catalog %q missing emotionMap[%q]", cat.Code, k)
			}
		}
		// Ensure DictLoadedFmt formats (count, path) cleanly without Sprintf errors.
		msg := fmt.Sprintf(cat.DictLoadedFmt, 3, "/tmp/user_dict.csv")
		if strings.Contains(msg, "%!") || !strings.Contains(msg, "3") || !strings.Contains(msg, "/tmp/user_dict.csv") {
			t.Errorf("catalog %q DictLoadedFmt misformatted: %q", cat.Code, msg)
		}
		delDic := fmt.Sprintf(cat.ConfirmDelDicFmt, 8, "105 MB", "/tmp/dic")
		if strings.Contains(delDic, "%!") {
			t.Errorf("catalog %q ConfirmDelDicFmt misformatted: %q", cat.Code, delDic)
		}
	}
}
