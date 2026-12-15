package main

import (
	"context"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

type macPasteAccess uint8

const (
	macPasteUnchecked macPasteAccess = iota
	macPasteChecking
	macPasteUnavailable
	macPasteDenied
	macPasteKeyboardOnly
	macPasteAccessibilityOnly
	macPasteReady
)

type macPasteState struct {
	access                            macPasteAccess
	afterUpdate, warning, scroll      bool
	repairing, repaired, repairFailed bool
}

// The helper can offer automatic paste if either permission is present.
// Only its actual keystroke capability says whether it can post Command+V.
func (s *macPasteState) observe(methods []string, err error) {
	shortcut := slices.Contains(methods, "shortcut")
	direct := slices.Contains(methods, "direct")
	switch {
	case err != nil || !slices.Contains(methods, "cmd"):
		s.access = macPasteUnavailable
	case shortcut && direct:
		s.access = macPasteReady
	case shortcut:
		s.access = macPasteKeyboardOnly
	case direct:
		s.access = macPasteAccessibilityOnly
	default:
		s.access = macPasteDenied
	}
	if s.afterUpdate || s.warning {
		s.warning = s.access != macPasteReady
		s.afterUpdate = false
	}
}

func (n *nativeMain) macPasteStatus(access macPasteAccess) string {
	switch access {
	case macPasteReady:
		return n.text("mac_paste_access_ready")
	case macPasteKeyboardOnly:
		return n.text("mac_paste_keyboard_only")
	case macPasteAccessibilityOnly:
		return n.text("mac_paste_missing_keyboard")
	case macPasteDenied:
		return n.text("mac_access_needed")
	case macPasteUnavailable:
		return n.text("platform_capabilities_unavailable")
	default:
		return n.text("common_loading")
	}
}

func (n *nativeMain) macPasteWarning(c *ui.Context) {
	ui.Show(func() bool { return n.presentation.status.Get().macPasteWarning }, func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(4, 8), style.Gap(8)).Children(func() {
			ui.Text(n.text("mac_paste_after_update")).Role(ui.RoleStatus).Style(style.Grow(1), style.Wrap(true))
			n.mainInputs().Button(c, controls.CommandOptions{Label: n.text("mac_paste_review")}).OnClick(n.viewAction(func() {
				n.macPaste.scroll = true
				n.openSettings()
				n.settingsSection = "clipboard"
				for id, open := range n.settingsOpen {
					open.Set(id == "clipboard")
				}
			}))
			n.mainInputs().Button(c, controls.CommandOptions{Label: n.text("common_close")}).
				OnClick(n.viewAction(func() { n.macPaste.warning = false }))
		})
	})
}

func (n *nativeMain) macPastePermissionRow(c *ui.Context) {
	form, label := n.settingsForm(), n.text("mac_accessibility")+" · ⌘V"
	state := nativeSettingsValue(n, func() macPasteState { return n.macPaste })
	if window := n.window; window != nil {
		ui.OnCleanup(window.OnFocus(func() {
			if n.settingsPaneVisible("clipboard") && !n.macPaste.repairing {
				n.refreshPasteOptions()
			}
		}))
	}
	row := form.Row(c, patterns.FormRowOptions{Stacked: true}).Key("mac-paste-access").
		Style(style.ColumnSpan(-1), style.Gap(6))
	row.Children(func() {
		form.InlineLabel(c, label, n.settingsHelpLabel(label), n.text("mac_paste_hint"))
		ui.DynamicOn(state.Get, func(s macPasteState) {
			status := n.macPasteStatus(s.access)
			// A process that was already running during a reset can still
			// report its previous grant. Only a fresh start can confirm it.
			restart := s.repaired || s.repairFailed
			if restart {
				status = n.text("mac_paste_restart")
			}
			form.StatusActions(status, s.access == macPasteReady && !s.repairing && !restart, func() {
				form.CompactAction(c, n.text("mac_open_settings"), s.repairing).OnClick(openAccessibilitySettings)
				if !restart {
					form.CompactAction(c, n.text("common_retry"), s.repairing || s.access == macPasteChecking || n.window == nil).
						OnClick(n.refreshPasteOptions)
				}
			})
			var help string
			switch {
			case s.repairFailed:
				help = n.text("mac_paste_repair_manual")
			case s.repaired:
				help = n.text("mac_paste_repair_next")
			case s.access != macPasteReady && s.access != macPasteChecking && s.access != macPasteUnchecked:
				help = n.text("mac_paste_repair_hint")
			}
			if help != "" {
				ui.Text(help).Role(ui.RoleStatus).Style(style.Wrap(true), style.TextColor(style.Palette.TextMuted))
			}
		})
		// Keep repair reachable even if macOS reports an old grant as valid.
		open := ui.NewSignal(false)
		form.InlineConfirmation(c, controls.InlineConfirmationOptions{
			Open: open.Get, Label: n.text("mac_paste_repair"), TriggerLabel: n.text("mac_paste_repair"),
			Prompt: n.text("mac_paste_repair_confirm"),
			OnRequest: func() {
				n.focusForInteraction()
				open.Set(true)
			},
			DialogActionsOptions: controls.DialogActionsOptions{
				CancelLabel: n.text("common_cancel"), ConfirmLabel: n.text("mac_paste_reset"),
				Busy:     func() bool { return state.Get().repairing },
				OnCancel: func() { open.Set(false) },
				OnConfirm: n.viewAction(func() {
					if open.Peek() {
						open.Set(false)
						n.repairMacPasteAccess()
					}
				}),
			},
		})
	})
	if n.macPaste.scroll {
		n.macPaste.scroll = false
		row.ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.Start})
	}
}

func (n *nativeMain) repairMacPasteAccess() {
	window, reset, session := n.window, n.resetMacPasteAccess, n.session
	if window == nil || reset == nil || session == nil || n.macPaste.repairing || !n.settingsPaneVisible("clipboard") {
		return
	}
	n.pasteProbe++
	n.macPaste.access = macPasteChecking
	n.macPaste.repairing, n.macPaste.repaired, n.macPaste.repairFailed = true, false, false
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := reset(ctx)
		window.Update(func() {
			if window.IsDestroyed() || n.window != window {
				return
			}
			n.macPaste.repairing, n.macPaste.repaired, n.macPaste.repairFailed = false, err == nil, err != nil
			n.macPaste.access = macPasteUnchecked
			n.syncNativeView()
			if n.session == session && window.IsVisible() && n.settingsPaneVisible("clipboard") {
				openAccessibilitySettings()
			}
			n.refreshPasteOptions()
		})
	}()
}
