package main

import (
	"bytes"
	"context"
	"github.com/MoeForge/moego/base64"
	"image"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/backgroundfiles"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/model"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

const (
	backgroundSetting = "app.custom_background"
	maxBackgroundFile = 10 << 20
	maxBackgroundWire = 16 << 20
)

var nativeBackgroundOpacity = nativeRangeSetting{key: "app.custom_background_opacity", unit: "%", maximum: 100, fallback: 45}

type nativeBackgroundKey struct {
	path, instance string
	epoch          uint64
}

type nativeBackground struct {
	opacityDraft *int
	key          nativeBackgroundKey
	bitmap       *ui.Bitmap
	gif          *nativeBackgroundGIF
	timer        *time.Timer
	pending      *nativeBackgroundKey
	enterUntil   time.Time
}

func (b *nativeBackground) pause() {
	b.pending = nil
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
}

func (n *nativeMain) clearBackground() {
	n.background.pause()
	n.background = nativeBackground{}
}

func (n *nativeMain) supportsCustomBackground() bool {
	if t := n.importedTheme; t != nil && t.skin != nil {
		return t.skin.Material() != "opaque"
	}
	return model.BuiltinSupportsCustomBackground(n.themeBase())
}

func (n *nativeMain) backgroundKey(state protocol.RuntimeState) nativeBackgroundKey {
	path := n.preferences[backgroundSetting]
	if path != "" && state.ServiceInstanceId != "" && n.supportsCustomBackground() {
		return nativeBackgroundKey{path: path, instance: state.ServiceInstanceId, epoch: state.PrivacyEpoch}
	}
	return nativeBackgroundKey{}
}

func (n *nativeMain) loadBackground() {
	key := n.backgroundKey(n.history.State())
	if key.path == "" {
		n.clearBackground()
		return
	}
	b := &n.background
	if b.pending != nil && *b.pending == key {
		return
	}
	if b.key == key && b.bitmap != nil {
		b.pending = nil
		n.animateBackground()
		return
	}
	n.replaceBackground(key)
}

func (n *nativeMain) replaceBackground(key nativeBackgroundKey) {
	if key.path == "" || n.session == nil {
		return
	}
	b := &n.background
	if b.key.instance != key.instance || b.key.epoch != key.epoch {
		draft := b.opacityDraft
		n.clearBackground()
		b.opacityDraft = draft
	} else {
		b.pause()
	}
	// A replacement may take a while to read and decode. Keep the already
	// authorized bitmap until its replacement is ready.
	b.pending = &key
	session := n.session
	go func() {
		ctx, cancel := context.WithTimeout(session, 5*time.Second)
		defer cancel()
		source, err := n.library.Background(ctx, key.epoch, key.path)
		var bitmap *ui.Bitmap
		var animation *nativeBackgroundGIF
		if err == nil && source != nil {
			bitmap, animation = decodeNativeBackground(*source)
		}
		n.updateIfChanged(session, func() bool {
			if b.pending != &key || n.backgroundKey(n.history.State()) != key {
				return false
			}
			b.pause()
			b.key, b.bitmap, b.gif = key, bitmap, animation
			if bitmap != nil {
				b.enterUntil = time.Now().Add(nativeAppearanceMotion)
				n.appearanceMotionUntil = b.enterUntil
			} else if n.notice == "" {
				n.notice = n.text("custom_background_load_failed")
			}
			n.animateBackground()
			n.revealWhenReady()
			return true
		})
	}()
}

func decodeNativeBackground(source string) (*ui.Bitmap, *nativeBackgroundGIF) {
	header, encoded, found := strings.Cut(source, ",")
	if !found || len(encoded) > base64.StdEncoding.EncodedLen(maxBackgroundWire) {
		return nil, nil
	}
	switch header {
	case "data:image/png;base64", "data:image/jpeg;base64", "data:image/gif;base64", "data:image/webp;base64":
	default:
		return nil, nil
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) > maxBackgroundWire {
		return nil, nil
	}
	keepEncoded := false
	defer func() {
		if !keepEncoded {
			clear(raw)
		}
	}()
	config, format, err := image.DecodeConfig(bytes.NewReader(raw))
	long, short := max(config.Width, config.Height), min(config.Width, config.Height)
	if err != nil || short <= 0 || long > 3840 || short > 2160 || header != "data:image/"+format+";base64" {
		return nil, nil
	}
	if format == "gif" {
		if animation := loadBackgroundGIF(raw); animation != nil {
			return ui.NewBitmap(animation.front), animation
		}
	}
	bitmap, err := ui.DecodeBitmap(raw)
	if err != nil {
		return nil, nil
	}
	// DecodeBitmap reuses its encoded bytes when a renderer releases the pixels.
	keepEncoded = true
	return bitmap, nil
}

func (n *nativeMain) currentBackgroundOpacity() int {
	if n.background.opacityDraft != nil {
		return *n.background.opacityDraft
	}
	return nativeBackgroundOpacity.value(n.preferences)
}

func (n *nativeMain) authorizedBackground() *ui.Bitmap {
	b := &n.background
	key := n.backgroundKey(n.history.State())
	if b.bitmap == nil || key.path == "" || b.key.instance != key.instance || b.key.epoch != key.epoch ||
		b.key != key && (b.pending == nil || *b.pending != key) {
		return nil
	}
	return b.bitmap
}

func (n *nativeMain) animateBackground() {
	b := &n.background
	if n.session == nil || b.gif == nil || b.timer != nil || !n.window.IsVisible() ||
		b.key != n.backgroundKey(n.history.State()) || n.currentBackgroundOpacity() == 0 {
		return
	}
	animation := b.gif
	delay, ok := animation.nextDelay()
	if !ok {
		return
	}
	session := n.session
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		mygo.RunOnMain(func() {
			if n.session != session || session.Err() != nil || n.window == nil || n.window.IsDestroyed() ||
				b.timer != timer || b.key != n.backgroundKey(n.history.State()) {
				return
			}
			b.timer = nil
			if !n.window.IsVisible() || n.currentBackgroundOpacity() == 0 {
				return
			}
			b.bitmap.Update(animation.advance())
			n.animateBackground()
		})
	})
	b.timer = timer
}

func (n *nativeMain) backgroundSettings(c *ui.Context) {
	if !n.supportsCustomBackground() {
		return
	}
	path := nativeSettingsValue(n, func() string { return n.displayedSetting(backgroundSetting, "") })
	disabled := nativeSettingsValue(n, func() bool { return n.appearanceChanging() || n.preferenceUnavailable(backgroundSetting) })
	filename := func() string {
		if value := path.Get(); value != "" {
			return filepath.Base(value)
		}
		return ""
	}
	ui.Column().Key("background").Style(s.ColumnSpan(-1), nativeSettingReveal).Children(func() {
		ui.Show(func() bool { return path.Get() != "" }, func() {
			n.backgroundControls(c, n.text("change_background"), filename, disabled.Get)
		}, func() {
			n.backgroundControls(c, n.text("choose_background"), filename, disabled.Get)
		})
	})
}

func (n *nativeMain) backgroundControls(c *ui.Context, label string, filename func() string, disabled func() bool) {
	n.settingsForm().FileChoice(c, patterns.FileChoiceOptions{
		Label: n.text("custom_background"), ChooseLabel: label, ClearLabel: n.text("clear_background"), Filename: filename,
		Disabled: disabled,
		OnChoose: func() { n.chooseBackground(label) },
		OnClear:  func() { n.saveSetting(backgroundSetting, "") },
	}, func() {
		n.rangeSetting(c, nativeBackgroundOpacity, n.text("background_opacity"), "", nativeBackgroundOpacity.value(n.preferences))
	})
}

func (n *nativeMain) chooseBackground(label string) {
	if n.appearanceChanging() || n.preferenceUnavailable(backgroundSetting) || n.preferenceBusy("app.theme") {
		return
	}
	selection := n.backgroundFiles.Begin(n.themeFileScope())
	if selection == nil {
		return
	}
	n.notice = ""
	n.syncNativeView()
	window, session, language, library := n.window, n.session, n.language(), n.library
	wasVisible, visibility := window.IsVisible(), n.shell.lifecycle.VisibilityRevision()
	// Keep docking suspended until the picker returns focus to this window.
	n.shell.dock.dialogs.Add(1)
	endDialog := n.shell.beginNativeDialog(window)
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: window, Title: label,
			Filters: []mygo.FileFilter{{Name: language.text("native_background_file_filter"), Extensions: []string{"png", "jpg", "jpeg", "webp", "gif"}}},
		})
		endDialog()
		result := selection.Apply(session, paths, err, maxBackgroundFile, n.shell.FileSize,
			func(ctx context.Context, scope backgroundfiles.Scope, path string) error {
				ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
				defer cancel()
				return library.setSettingOwned(ctx, backgroundSetting, path, scope)
			})
		mygo.RunOnMain(func() {
			defer n.shell.dock.dialogs.Add(-1)
			if window.IsDestroyed() || session.Err() != nil || n.session != session {
				return
			}
			defer n.syncNativeView()
			current := n.backgroundFiles.Finish(selection, n.themeFileScope())
			if wasVisible && visibility == n.shell.lifecycle.VisibilityRevision() && !window.IsMinimized() {
				n.shell.dock.shown = time.Now()
				if !window.IsVisible() {
					window.Show()
				}
				if !window.IsFocused() {
					window.Focus()
				}
			}
			if !current {
				n.readViewSettings()
				return
			}
			switch result.Status {
			case backgroundfiles.Saved:
				if result.Path == n.preferences[backgroundSetting] {
					n.replaceBackground(n.backgroundKey(n.history.State()))
				} else {
					n.applySavedSetting(backgroundSetting, result.Path)
				}
				n.refreshViewSettings()
				n.notice = ""
			case backgroundfiles.TooLarge:
				n.readViewSettings()
				n.notice = language.text("background_size_error")
			case backgroundfiles.Failed:
				n.readViewSettings()
				n.notice = language.text("custom_background_save_failed")
			default:
				n.readViewSettings()
				n.notice = ""
			}
		})
	}()
}
