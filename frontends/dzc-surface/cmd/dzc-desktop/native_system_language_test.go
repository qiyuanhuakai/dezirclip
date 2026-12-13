package main

import "testing"

func TestSystemLanguageDefaultsAndOverrides(t *testing.T) {
	for tag, expected := range map[string]nativeLanguage{
		"zh_CN.UTF-8": "zh", "zh-Hans-HK": "zh", "zh_HK": "tw", "zh-TW": "tw", "zh-MO": "tw", "zh-Hant": "tw",
		"C": "en", "en-GB": "en", "fr_FR": "en", "": "en",
	} {
		if got := languageForTag(tag); got != expected {
			t.Errorf("locale %q: got %s, want %s", tag, got, expected)
		}
	}
	for _, saved := range []string{"zh", "tw", "en"} {
		if string(mainLanguage(saved)) != saved {
			t.Errorf("lost override %s", saved)
		}
	}
	if mainLanguage("") != mainLanguage("system") {
		t.Error("missing preference must follow system")
	}
}
