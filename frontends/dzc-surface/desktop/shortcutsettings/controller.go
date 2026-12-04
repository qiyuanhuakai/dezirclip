// Package shortcutsettings owns shortcut settings writes for one presentation.
package shortcutsettings

import (
	"context"

	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/preferences"
)

const MainKey = "app.hotkey"

type Port interface {
	SetMainHotkeys(context.Context, string, uint64) error
	SetSearchHotkey(context.Context, string, uint64) error
	SetPasteHotkey(context.Context, string, string, uint64) error
	SetPrivacyHotkey(context.Context, string) (string, error)
	SetPanelHotkey(context.Context, string, string, uint64) error
}

type Write struct {
	scope      preferences.Scope
	key, value string
}

type Controller struct {
	pending *Write
}

func (c *Controller) Pending() bool { return c.pending != nil }

func (c *Controller) Begin(scope preferences.Scope, key, value string) *Write {
	if c.Pending() || scope.Host == "" {
		return nil
	}
	write := &Write{scope: scope, key: key, value: value}
	c.pending = write
	return write
}

func (c *Controller) Retire() { c.pending = nil }

func (c *Controller) Finish(write *Write, scope preferences.Scope) bool {
	if write == nil || c.pending != write {
		return false
	}
	c.Retire()
	return write.scope == scope
}

// Save retains the epoch for registrations that accept one. Finish guards the
// result against changes to the Host or epoch on the presentation thread.
func (w *Write) Save(ctx context.Context, port Port) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var err error
	switch w.key {
	case MainKey:
		err = port.SetMainHotkeys(ctx, w.value, w.scope.Epoch)
	case "app.search_hotkey":
		err = port.SetSearchHotkey(ctx, w.value, w.scope.Epoch)
	case "app.sequential_hotkey", "app.rich_paste_hotkey":
		err = port.SetPasteHotkey(ctx, w.key, w.value, w.scope.Epoch)
	case "app.privacy_session_hotkey":
		return port.SetPrivacyHotkey(ctx, w.value)
	default:
		err = port.SetPanelHotkey(ctx, w.key, w.value, w.scope.Epoch)
	}
	return w.value, err
}
