package acceptance

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/godbus/dbus/v5"
	x "github.com/jezek/xgb/xproto"
	"strconv"
)

const (
	expandable = 1 << 9
	expanded   = 1 << 10
	focusable  = 1 << 11
)

func (n *nativeSession) widget(label string, mask uint32) (node, bool) {
	root, ok := n.frame(mainTitle)
	if !ok {
		return node{}, false
	}
	return n.find(root, func(it node) bool {
		return it.name == label && n.state(it.ref)&mask == mask
	})
}
func (n *nativeSession) has(label string) bool {
	_, ok := n.widget(label, 0)
	return ok
}
func (n *nativeSession) press(labels ...string) error {
	var pt image.Point
	e := n.wait("click "+strings.Join(labels, "/"), func() bool {
		w := n.viewable(mainTitle)
		if w == 0 || n.focus(w) != nil {
			return false
		}
		for _, label := range labels {
			if target, ok := n.widget(label, focusable|sensitive); ok {
				pt, ok = n.point(w, target)
				return ok
			}
		}
		return false
	})
	if e != nil {
		return e
	}
	return n.click(1, pt)
}
func (n *nativeSession) setting(key, value string) bool {
	var got string
	return json.Unmarshal([]byte(n.c.db("setting", "app."+key)), &got) == nil && got == value
}

func (n *nativeSession) settings() error {
	c := n.c
	if _, e := n.row(mainTitle, decoy); e != nil {
		return e
	}
	w := n.viewable(mainTitle)
	save := func(label, key, value string) error {
		if e := n.press(label); e != nil {
			return e
		}
		return n.wait("in-place "+key+"="+value, func() bool { return n.setting(key, value) && n.viewable(mainTitle) == w })
	}
	if e := n.press("Settings"); e != nil {
		return e
	}
	if e := n.visible(mainTitle, "Launch at Startup"); e != nil {
		return e
	}
	if n.has("Privacy Protection") {
		return errors.New("privacy expanded on entering settings")
	}
	if e := n.press("Privacy"); e != nil {
		return e
	}
	if e := n.visible(mainTitle, "Privacy Protection"); e != nil {
		return e
	}
	if e := n.press("Close", "Back"); e != nil {
		return e
	}
	if e := n.press("Settings"); e != nil {
		return e
	}
	if e := n.visible(mainTitle, "Launch at Startup"); e != nil {
		return e
	}
	if n.has("Privacy Protection") {
		return errors.New("privacy expanded on reopening settings")
	}
	path := filepath.Join(c.p.dir, "config", "autostart", "dezirclip.desktop")
	if _, e := os.Stat(path); !os.IsNotExist(e) {
		return errors.New("unexpected login entry")
	}
	if e := n.press("Launch at Startup"); e != nil {
		return e
	}
	if e := n.wait("XDG login entry", func() bool { b, e := os.ReadFile(path); return e == nil && strings.Contains(string(b), "--minimized") }); e != nil {
		return e
	}
	if e := n.press("Launch at Startup"); e != nil {
		return e
	}
	if e := n.wait("remove XDG login entry", func() bool { _, e := os.Stat(path); return os.IsNotExist(e) }); e != nil {
		return e
	}
	for _, value := range []string{"true", "false"} {
		if e := save("Keep on top", "window_pinned", value); e != nil {
			return e
		}
	}
	if e := save("Sound Effects", "sound_enabled", "true"); e != nil {
		return e
	}
	if e := n.visible(mainTitle, "Sound Volume"); e != nil {
		return e
	}
	if e := n.press("About"); e != nil {
		return e
	}
	details := func(want bool) error {
		return n.wait("build details disclosure", func() bool {
			item, ok := n.widget("View build details", sensitive|expandable)
			if !ok {
				return false
			}
			state := n.state(item.ref)
			return (state&expanded != 0) == want && (!want || state&focused != 0) && n.has("Target platform") == want && n.has("Database schema version") == want
		})
	}
	if e := details(false); e != nil {
		return e
	}
	if e := n.press("View build details"); e != nil {
		return e
	}
	if e := details(true); e != nil {
		return e
	}
	if e := n.chord(returnKey); e != nil {
		return e
	}
	if e := details(false); e != nil {
		return e
	}
	for _, label := range []string{"Preview", "Stable"} {
		if e := save(label, "update_channel", strings.ToLower(label)); e != nil {
			return e
		}
		if e := n.visible(mainTitle, "Check for updates automatically"); e != nil {
			return e
		}
	}
	if e := n.press("Privacy"); e != nil {
		return e
	}
	if e := save("Privacy Protection", "privacy_protection", "false"); e != nil {
		return e
	}
	if e := n.press("Tools"); e != nil {
		return e
	}
	for _, row := range [][2]string{{"Double ring", "ring"}, {"Single ring", "single-ring"}, {"List", "list"}} {
		if e := save(row[0], "quick_paste_layout", row[1]); e != nil {
			return e
		}
		if e := n.wait("conditional ring controls", func() bool { return n.has("Full ring sectors") == (row[1] != "list") }); e != nil {
			return e
		}
	}
	if e := n.press("Appearance"); e != nil {
		return e
	}
	// The theme selector is a searchable combobox. Only its field is
	// focusable while closed. Filter the actual popup before committing
	// and keep checking the persisted value and the original window.
	if e := n.press("Visual Theme"); e != nil {
		return e
	}
	if e := n.wait("theme filter focus", func() bool { _, ok := n.widget("Visual Theme", focused|sensitive); return ok }); e != nil {
		return e
	}
	if e := n.typeText("flatwhite"); e != nil {
		return e
	}
	if e := n.wait("filtered FlatWhite option", func() bool { return n.has("FlatWhite") && !n.has("Mica") }); e != nil {
		return e
	}
	if e := n.chord(returnKey); e != nil {
		return e
	}
	if e := n.wait("in-place theme=macos", func() bool { return n.setting("theme", "macos") && n.viewable(mainTitle) == w }); e != nil {
		return e
	}
	for _, row := range [][3]string{{"Dark", "color_mode", "dark"}, {"Compact history", "compact_mode", "true"}} {
		if e := save(row[0], row[1], row[2]); e != nil {
			return e
		}
	}
	if e := n.opacityKeys(w); e != nil {
		return e
	}
	if e := n.press("Close"); e != nil {
		return e
	}
	if e := n.press("Emoji"); e != nil {
		return e
	}
	for _, tab := range []string{"Symbols", "Favorites", "Emoji"} {
		if e := save(tab, "emoji_panel_tab", strings.ToLower(tab)); e != nil {
			return e
		}
		if e := n.wait("selected emoji tab", func() bool { _, ok := n.widget(tab, selected); return ok }); e != nil {
			return e
		}
		if tab == "Favorites" {
			if e := n.visible(mainTitle, "Add emoji"); e != nil {
				return e
			}
		}
	}
	if e := n.press("Back"); e != nil {
		return e
	}
	if e := n.press("Settings"); e != nil {
		return e
	}
	if e := n.press("Reset to Defaults"); e != nil {
		return e
	}
	if e := n.wait("safe initial confirmation focus", func() bool { _, ok := n.widget("Cancel", focused); return ok }); e != nil {
		return e
	}
	if e := n.press("Confirm"); e != nil {
		return e
	}
	if e := n.wait("defaults restored without losing history", func() bool {
		return n.setting("theme", "mica") && n.setting("hotkey", "Ctrl+Alt+V") && n.setting("quick_paste_hotkey", "Alt+C") && !n.setting("search_hotkey", "Ctrl+Alt+V") && n.setting("hide_tray_icon", "false") && n.viewable(mainTitle) == w
	}); e != nil {
		return e
	}
	if e := n.trayItem("Quit", false); e != nil {
		return e
	}
	if e := n.press("Close", "关闭"); e != nil {
		return e
	}
	if _, e := n.row(mainTitle, decoy); e != nil {
		return e
	}
	if e := n.hide(); e != nil {
		return e
	}
	if e := n.chord(controlKey, shiftKey, f8Key); e != nil {
		return e
	}
	time.Sleep(450 * time.Millisecond)
	if n.viewable(mainTitle) != 0 {
		return errors.New("retired shortcut still active")
	}
	if e := n.chord(controlKey, altKey, 'v'); e != nil {
		return e
	}
	return n.wait("default shortcut reopens original renderer", func() bool { return n.viewable(mainTitle) == w })
}
func (n *nativeSession) opacityKeys(w x.Window) error {
	const label = "Preview opacity"
	if e := n.visible(mainTitle, label); e != nil {
		return e
	}
	for _, row := range []struct {
		key   uint32
		value string
	}{{0xff57, "100"}, {0xff51, "99"}, {0xff50, "0"}} {
		// A successful save may briefly disable its input. Re-enter by keyboard.
		for i := 0; i < 64; i++ {
			if _, ok := n.widget(label, focused|sensitive); ok {
				break
			}
			if e := n.chord(0xff09); e != nil {
				return e
			}
			time.Sleep(60 * time.Millisecond)
		}
		if _, ok := n.widget(label, focused|sensitive); !ok {
			return errors.New("keyboard could not reach opacity")
		}
		if e := n.chord(row.key); e != nil {
			return e
		}
		last := "no value for slider"
		if e := n.wait(fmt.Sprintf("opacity %s", row.value), func() bool {
			frame, ok := n.frame(mainTitle)
			if !ok {
				return false
			}
			var actual dbus.Variant
			_, ok = n.find(frame, func(item node) bool {
				return item.name == label && n.state(item.ref)&sensitive != 0 && n.call(item.ref, "org.freedesktop.DBus.Properties.Get", &actual, spi+"Value", "CurrentValue") == nil
			})
			if !ok {
				return false
			}
			want, _ := strconv.ParseFloat(row.value, 64)
			last = fmt.Sprintf("got=%T/%v saved=%s", actual.Value(), actual.Value(), n.c.db("setting", "app.preview_opacity"))
			return actual.Value() == want && n.setting("preview_opacity", row.value) && n.viewable(mainTitle) == w
		}); e != nil {
			return fmt.Errorf("%w: %s", e, last)
		}
	}
	return nil
}
