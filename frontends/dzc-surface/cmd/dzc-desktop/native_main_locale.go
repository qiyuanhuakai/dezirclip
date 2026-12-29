package main

import (
	_ "embed"
	"github.com/MoeForge/moego/json"
	"os"
	"runtime"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo"
)

//go:embed native-main-messages.json
var nativeMainMessagesJSON []byte

type nativeLanguage string

var nativeMainMessages = func() map[nativeLanguage]map[string]string {
	var messages map[nativeLanguage]map[string]string
	if err := json.Unmarshal(nativeMainMessagesJSON, &messages); err != nil {
		panic(err)
	}
	return messages
}()

// Read the OS preference on the UI thread, before applying any app override.
// Renderers and background work then use the same immutable snapshot.
var systemLanguage atomic.Value

func initializeSystemLanguage() {
	tag := ""
	if runtime.GOOS == "linux" {
		for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
			if tag = strings.TrimSpace(os.Getenv(key)); tag != "" {
				break
			}
		}
	} else if preferred := mygo.App.PreferredLanguages(); len(preferred) > 0 {
		tag = preferred[0]
	}
	systemLanguage.Store(languageForTag(tag))
}

func languageForTag(tag string) nativeLanguage {
	tag, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(tag)), ".")
	tag, _, _ = strings.Cut(tag, "@")
	parts := strings.Split(strings.ReplaceAll(tag, "_", "-"), "-")
	if parts[0] != "zh" {
		return "en"
	}
	result := nativeLanguage("zh")
	for _, part := range parts[1:] {
		switch part {
		case "hans":
			return "zh"
		case "hant", "tw", "hk", "mo":
			result = "tw"
		}
	}
	return result
}

func mainLanguage(saved string) nativeLanguage {
	switch saved {
	case "zh", "en", "tw":
		return nativeLanguage(saved)
	}
	if language, ok := systemLanguage.Load().(nativeLanguage); ok {
		return language
	}
	return "en"
}

func (language nativeLanguage) trayLabels() [4]string {
	switch language {
	case "zh":
		return [4]string{"显示／隐藏", "设置", "快速粘贴", "退出"}
	case "tw":
		return [4]string{"顯示／隱藏", "設定", "快速貼上", "結束"}
	default:
		return [4]string{"Show/Hide", "Settings", "Quick Paste", "Quit"}
	}
}

func (language nativeLanguage) menuBarLabels() [5]string {
	base := language.trayLabels()
	return [5]string{base[0], base[1] + "…", base[2], language.text("mac_accessibility") + "…", base[3] + " DezirClip"}
}

func (language nativeLanguage) text(key string, english ...string) string {
	if language == "en" && len(english) != 0 {
		return english[0]
	}
	if message := nativeMainMessages[language][key]; message != "" {
		return message
	}
	return nativeMainMessages["en"][key]
}

func (n *nativeMain) language() nativeLanguage { return mainLanguage(n.preferences["app.language"]) }

func (n *nativeMain) text(key string, english ...string) string {
	return n.language().text(key, english...)
}

func (a previewAppearance) windowTitle(pinned bool) string {
	// The other desktops also use these titles as window identifiers.
	if runtime.GOOS != "darwin" {
		if pinned {
			return "DezirClip 固定预览"
		}
		return "DezirClip 悬浮预览"
	}
	lang := mainLanguage(a.Language)
	if pinned {
		return "DezirClip " + lang.text("native_preview_pinned")
	}
	return "DezirClip " + lang.text("preview_toolbar_title")
}
