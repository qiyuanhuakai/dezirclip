package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func TestNativeEmojiTabsPreserveCharacterTheme(t *testing.T) {
	n := nativeMain{theme: "liquid-glass", mode: "light", session: t.Context(), preferences: map[string]string{
		"app.language": "zh-CN", "app.surface_opacity": "30",
		backgroundSetting: "fixture.png", "app.custom_background_opacity": "100",
	}}
	setHistoryState(&n.history, protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 3})
	shade := color.RGBA{R: 245, G: 207, B: 224, A: 255}
	pixels := image.NewRGBA(image.Rect(0, 0, 2, 2))
	draw.Draw(pixels, pixels.Bounds(), image.NewUniform(shade), image.Point{}, draw.Src)
	n.background = nativeBackground{key: n.backgroundKey(n.history.State()), bitmap: ui.NewBitmap(pixels)}
	kit := n.mainKit()
	tabs := []uikit.CharacterTab{
		{ID: "emoji", Label: n.text("emoji_tab")},
		{ID: "symbols", Label: n.text("emoji_symbols_tab")},
		{ID: "favorites", Label: n.text("emoji_favorites")},
	}
	render := func(strip func(*ui.Context)) *ui.Tester {
		return ui.NewTester(func(c *ui.Context) {
			kit.Apply(c)
			ui.Box(c).Fill().Children(func() {
				n.drawBackground(c, 0)
				ui.Column(c.Key("surface")).Absolute().Top(0).Right(0).Bottom(0).Left(0).Children(func() {
					kit.CharacterPanel(c.Key("panel"), 420, func(float32) { strip(c.Key("tabs")) })
				})
			})
		}, 420, 100)
	}
	for i, tab := range tabs {
		t.Run(tab.ID, func(t *testing.T) {
			want := render(func(c *ui.Context) { kit.CharacterTabs(c, tabs, tab.ID, false, func(string) {}) })
			selected := tab.ID
			var picks []string
			view := render(func(c *ui.Context) {
				n.emojiTabStrip(c, kit, selected, func(next string) {
					selected = next
					picks = append(picks, next)
				})
			})
			frame := view.Image()
			if pixel := frame.RGBAAt(200, 80); pixel != shade {
				t.Fatalf("wallpaper pixel = %v, want %v", pixel, shade)
			}
			bounds, found := view.Find(tab.Label)
			if !found || frame.RGBAAt(int(bounds.X+bounds.W/4), int(bounds.Y+bounds.H/2)) == shade {
				t.Fatalf("selected tab %q is not visible above the wallpaper", tab.Label)
			}
			if !bytes.Equal(frame.Pix, want.Image().Pix) {
				t.Fatal("emoji tabs differ from the character theme's layout or paint")
			}
			if err := view.Click(tab.Label); err != nil || len(picks) != 0 {
				t.Fatalf("clicking the selected tab changed the selection: %v, %v", picks, err)
			}
			next := tabs[(i+1)%len(tabs)]
			if err := view.Click(next.Label); err != nil || len(picks) != 1 || picks[0] != next.ID {
				t.Fatalf("clicking %s requested %v: %v", next.ID, picks, err)
			}
		})
	}
}

func TestCharacterCatalogSearch(t *testing.T) {
	for _, example := range []struct{ tab, query, value string }{
		{"emoji", "笑脸", "😀"},
		{"emoji", "愛心", "❤️"},
		{"emoji", ":grinning:", "😀"},
		{"emoji", "❤", "❤️"},
		{"symbols", "U+2A7D", "⩽"},
		{"symbols", "slanted equal", "⩽"},
		{"symbols", "左右雙箭頭", "⇔"},
		{"symbols", "約等", "≈"},
		{"symbols", "平方根", "√"},
		{"symbols", "向右的虛線箭頭", "⇢"},
		{"symbols", "向右的虛箭頭", "⇢"},
		{"emoji", "笑到打滕", "🤣"},
		{"symbols", "段落符號", "¶"},
		{"symbols", "圆周率", "π"},
		{"symbols", "slnted equal", "⩽"},
		{"symbols", "inifinity", "∞"},
		{"symbols", "ＩＮＦＩＮＩＴＹ", "∞"},
		{"symbols", ":", ":"},
		{"emoji", "笑到打滾", "🤣"},
		{"emoji", "puppy eyes", "🥺"},
		{"emoji", "buterfly", "🦋"},
		{"emoji", "点赞", "👍"},
		{"emoji", "比個心", "🫶"},
		{"emoji", "中国国旗", "🇨🇳"},
		{"emoji", "英國旗幟", "🇬🇧"},
		{"emoji", "EU flag", "🇪🇺"},
	} {
		t.Run(example.tab+"/"+example.query, func(t *testing.T) {
			for _, group := range searchCharacters(example.tab, example.query) {
				for _, entry := range group.Entries {
					if entry.Value == example.value {
						return
					}
				}
			}
			t.Fatalf("search did not include %q", example.value)
		})
	}
	if len(searchCharacters("symbols", "😀")) != 0 {
		t.Fatal("emoji presentation leaked into the standalone symbol results")
	}
}

func TestCharacterSearchRanksPracticalNamesFirst(t *testing.T) {
	for _, example := range []struct{ tab, query, value string }{
		{"symbols", "打勾", "✓"},
		{"emoji", "笑到哭", "😂"},
	} {
		groups := searchCharacters(example.tab, example.query)
		if len(groups) == 0 || groups[0].Entries[0].Value != example.value {
			t.Fatalf("%q did not return %q first", example.query, example.value)
		}
	}
}
