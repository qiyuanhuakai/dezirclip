package main

import (
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/entryedit"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/windowappearance"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/desktop"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
)

func (n *nativeMain) currentSurfaceOpacity() int {
	if n.surfaceOpacityDraft != nil {
		return *n.surfaceOpacityDraft
	}
	return opacityPreference(n.preferences["app.surface_opacity"])
}

func (n *nativeMain) controlSurfaceOpacity() int {
	if presentation := n.presentation; presentation != nil {
		return presentation.surface.Get().opacity
	}
	return n.currentSurfaceOpacity()
}

// The slider controls one surface. Give the card some of the pigment and
// solve for the remaining window tint: 1-(1-card)*(1-window) = opacity.
// The compositor blends sharp/blurred detail separately, below both tints.
type glassLayers struct {
	blur, card int
	tint       float32
}

func desktopGlassLayers(percent int) glassLayers {
	p := min(100, max(0, percent))
	const cardShare = 32
	return glassLayers{
		card: (p*cardShare + 50) / 100,
		tint: float32(p*(100-cardShare)) / float32(10000-p*cardShare),
		blur: (p*40 + 99) / 100,
	}
}

func (n *nativeMain) desktopGlass() bool {
	return runtime.GOOS == "windows" && n.windows11 && n.theme == windowappearance.LiquidGlass
}

func (n *nativeMain) glassBrushOpacity() int {
	if n.desktopGlass() && n.presentation != nil {
		if s := n.presentation.surface.Get(); s.bitmap == nil {
			return desktopGlassLayers(s.opacity).blur
		}
	}
	return n.controlSurfaceOpacity()
}

const nativeAppearanceMotion = 160 * time.Millisecond

var nativePanelEnter = style.Of(
	ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond}, Pose: true, Opacity: true}),
	style.Enter(style.Y(4), style.Opacity(.8)),
)

var nativeSettingReveal = style.Of(
	ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: nativeAppearanceMotion}, Pose: true, Height: true}),
	style.Enter(style.Y(-4), style.Collapse(true)), style.Exit(style.Y(-4), style.Collapse(true)),
)

func animateNativeChange(element ui.Element, _ string, revision uint64, displayed *uint64) {
	if revision == 0 || *displayed == revision {
		return
	}
	*displayed = revision
	element.Style(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: nativeAppearanceMotion}, Opacity: true}),
		style.Enter(style.Opacity(.88)))
}

func (n *nativeMain) applyWindowTheme(c *ui.Context, tokens theme.Tokens) {
	if font := strings.TrimSpace(nativeInterfaceFont(n.preferences)); font != "" {
		tokens.FontFamilies = []string{font}
	}
	palette := theme.Window(tokens, n.mode == "dark")
	if n.ruledLayout() {
		// Legacy window tokens have no onAccent role. The foreground of
		// index tabs and selected numbers comes from the compiled pair.
		if kit, ok := n.builtinRecipeKit(); ok {
			ink := kit.Theme(c)
			palette.Accent, palette.AccentText = ink.Accent, ink.AccentText
			palette.Focus = ink.Focus
		}
	}
	c.SetTheme(palette)
}

// Seed the first frame before MyGo starts tracking reads in the window body.
func (n *nativeMain) windowContent() func() {
	if n.presentation == nil {
		n.presentation = newNativePresentation()
	}
	if n.historyScroll == nil {
		n.historyScroll = ui.NewScrollState()
	}
	n.syncNativeView()
	return n.drawWindow
}

func (n *nativeMain) drawWindow() {
	c := ui.Current()
	if pointer, ok := any(c).(interface{ SetEditorPress(func()) }); ok {
		pointer.SetEditorPress(n.focusForInteraction)
	}
	presentation := n.presentation
	// System changes can replace the host layout and all its editor owners.
	// Never do that in the middle of a text session. A new request cancels
	// the previous watcher. No timer or frame loop runs at rest.
	ui.Watch(presentation.pendingDark.Get, func(dark, _ *bool) {
		if dark == nil {
			return
		}
		apply := func() {
			if presentation != n.presentation || presentation.pendingDark.Peek() != dark {
				return
			}
			if mode := n.preferences["app.color_mode"]; mode != "light" && mode != "dark" && c.FocusTakesText() {
				return
			}
			presentation.pendingDark.Set(nil)
			n.applySystemAppearance(*dark)
		}
		apply()
		if presentation.pendingDark.Peek() == dark {
			ui.AfterFrame(apply)
		}
	})
	shell := ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Overflow(style.Clip))
	shell.Children(func() {
		if runtime.GOOS == "linux" {
			// GTK4 can route Escape back to a programmatic drag's source window.
			ui.Show(presentation.fileDragActive.Get, func() {
				ui.Shortcut(0, ui.KeyEscape, n.cancelNativeFileDrag)
			})
		}
		ui.DynamicOn(presentation.appearance.Get, func(appearance nativeWindowAppearance) {
			preset := n.preset()
			tokens := preset.Tokens()
			n.applyWindowTheme(c, tokens)
			// The enclosing appearance binding owns this palette snapshot.
			windowTheme := ui.Untrack(c.Theme)
			base, border := windowTheme.Background, windowTheme.Border
			var radius float32
			if runtime.GOOS == "linux" && appearance.base != "retro" {
				radius = float32(tokens.Radius)
			}
			frame := n.windowFrame()
			n.materialInfo = frame.Observe(c, n.window, n.mode, "history", n.glassBrushOpacity, func() bool {
				s := presentation.surface.Get()
				return s.bitmap != nil && (frame.Kind != windowappearance.LiquidGlass || !s.transparentCanvas())
			})
			glass := n.window != nil && windowappearance.SystemGlass(frame.Kind)
			// PlatformInfo already reports Windows 11. Only apply the reduced
			// tint over brushes actually installed for this frame.
			brush := frame.WindowsBackdrop()
			systemTint := n.windows11 && (brush == "mica" || brush == "acrylic" ||
				brush == windowappearance.Blur && n.window != nil && windowappearance.Active(n.window, frame.Kind))
			waylandTint := platform.NativeWayland() &&
				(appearance.base == "mica" || appearance.base == "acrylic")
			hasMaterial := glass || preset.SurfaceTint() != ""
			if active := n.importedTheme; active != nil && active.skin != nil {
				window, _ := active.skin.Window(n.mode, n.window != nil && windowappearance.Active(n.window, frame.Kind))
				radius = window.Radius
				border = style.Color{R: window.Border[0], G: window.Border[1], B: window.Border[2], A: window.Border[3]}
				hasMaterial = active.skin.Material() != "opaque"
			}
			if shape := n.layoutShape(); shape != nil {
				radius = shape.Radius
				if shape.Kind == "path" {
					hasMaterial = false
					glass = false
				}
			}
			if glass {
				ui.Effect(func() {
					windowappearance.TintGlass(n.window, preset.WindowBackground(100), presentation.surface.Get().opacity)
				})
			}
			if hasMaterial || radius > 0 || n.layoutShape() != nil {
				palette := *windowTheme
				palette.Background = style.Transparent
				c.SetTheme(&palette)
			}
			n.drawNativeSurface(c, base, border, radius, hasMaterial, func(state nativeWindowSurface) style.Color {
				if c.Preferences().ReduceTransparency || c.Preferences().HighContrast {
					return base
				}
				if glass && state.bitmap == nil {
					return style.Transparent
				}
				if n.desktopGlass() && state.bitmap == nil {
					return preset.WindowBackground(100).Alpha(desktopGlassLayers(state.opacity).tint)
				}
				if systemTint && state.bitmap == nil {
					return preset.SystemBackdropBackground(state.opacity)
				}
				if waylandTint && state.bitmap == nil {
					return preset.WindowBackground(100).Alpha(waylandMaterialAlpha(appearance.base, state.opacity))
				}
				return preset.WindowBackground(state.opacity)
			})
		})
	})
}

func (n *nativeMain) drawNativeSurface(c *ui.Context, base, border style.Color, radius float32, material bool,
	tint func(nativeWindowSurface) style.Color) {
	presentation := n.presentation
	backgroundScope := ui.NewMemo(func() historyScope { return presentation.surface.Get().scope })
	surface := ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Radius(radius), style.Overflow(style.Clip))
	windowappearance.BindOutline(n.window, surface, n.mainInputShape(), radius)
	surface.Children(func() {
		ui.Dynamic(func() {
			backgroundScope.Get()
			ui.Show(func() bool { return presentation.surface.Get().bitmap != nil }, func() {
				picture := ui.Image(func() ui.ImageSource { return presentation.surface.Get().bitmap }).Fit(ui.Cover)
				picture.Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0),
					style.Opacity(func() float32 { return float32(presentation.surface.Get().backgroundOpacity) / 100 })).
					PassThrough(true).ContentTransition(ui.ContentTransition{Animation: ui.Animation{Duration: nativeAppearanceMotion}})
			})
		})
		main := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(6), style.Radius(radius),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: nativeAppearanceMotion}, Colors: !n.desktopGlass()}),
			style.Background(func() style.Color {
				if material {
					return tint(presentation.surface.Get())
				}
				return base
			}), style.Dynamic(func() style.Attr {
				if presentation.surface.Get().bordered {
					return style.Of(style.BorderWidth(1), style.BorderColor(border))
				}
				return style.BorderWidth(0)
			}))
		frame := n.windowFrame()
		liquid := frame.Kind == windowappearance.LiquidGlass
		if liquid && !windowappearance.SystemGlass(frame.Kind) {
			main.Style(desktop.GlassRim(c, main, n.mode == "dark", n.controlSurfaceOpacity))
			if runtime.GOOS == "windows" && n.window != nil {
				ui.Effect(func() {
					s, prefs := presentation.surface.Get(), c.Preferences()
					windowappearance.SetRefraction(n.window, s.refract && s.bitmap == nil && s.opacity > 0 && !prefs.HighContrast && !prefs.ReduceTransparency && !prefs.ReduceMotion)
				})
			}
		}
		if active := n.importedTheme; active != nil && active.skin != nil && frame.Kind != "contour" && (liquid || !active.skin.UsesWindowTint(n.mode)) {
			useHostTint := liquid && active.skin.UsesWindowTint(n.mode) || n.window != nil && windowappearance.SystemGlass(frame.Kind)
			if backdrop, err := active.skin.Backdrop(n.mode, n.window != nil && windowappearance.Active(n.window, frame.Kind)); err == nil {
				main.MaterialFunc(func() ui.Material {
					state := presentation.surface.Get()
					// The MyGo lens needs pixels painted by this window. Keep
					// the platform underlay and live tint when no image is present.
					if prefs := c.Preferences(); state.bitmap == nil && useHostTint && !prefs.ReduceTransparency && !prefs.HighContrast {
						return nil
					}
					current := backdrop
					current.Opacity, current.OverImage = state.opacity, state.bitmap != nil
					current.TranslucentImage = state.transparentCanvas()
					// The pinned Backdrop is a comparable value. MyGo can skip a
					// repaint when neither the opacity nor the image has changed.
					return current
				})
			}
		}
		windowappearance.PadContent(main, n.layoutShape(), 0)
		main.Children(func() {
			n.drawNativeContent(c, material)
		})
	})
}

func (n *nativeMain) drawNativeContent(c *ui.Context, hasSurfaceOpacity bool) {
	presentation := n.presentation
	var tagQueryFocused bool
	search := n.bindClipboardSearch(c)
	toolbar := n.mainToolbar()
	customNav := ui.NewMemo(func() bool { return n.activeLayout().At(c.Size().Get().Width) != nil })
	toolbar.Header(c, func() patterns.ToolbarOptions {
		state := presentation.chrome.Get()
		options := n.nativeHeaderChrome(state)
		if state.pane == paneHistory && customNav.Get() {
			options.Actions = options.Actions[len(options.Actions)-1:]
		}
		return options
	}, func() {
		ui.Show(n.clipboardSearch().visible.Get, func() {
			n.drawClipboardSearch(c, toolbar, search)
		})
	})
	size := c.Size()
	ui.Watch(func() bool {
		w := size.Get().Width
		return n.activeLayout().At(w).SettingsMode(w, nativeSplitWidth) == "rail"
	}, func(wide, _ bool) {
		if n.settingsWide == wide {
			return
		}
		n.settingsWide = wide
		// Reflow unmounts and rebinds settings. Only notify the new
		// subscribers after MyGo has finished the current render.
		c.Post(func() {
			if presentation != n.presentation || n.settingsWide != wide {
				return
			}
			n.syncSettingsView()
			n.syncBackgroundUpdate()
		})
	})
	n.drawBackgroundUpdate(c, presentation.backgroundUpdate.Get)
	toolbar.WindowContent(c, func() {
		ui.Dynamic(func() {
			switch presentation.pane.Get() {
			case paneSettings:
				var opacity *int
				if hasSurfaceOpacity {
					value := presentation.surface.Peek().opacity
					opacity = &value
				}
				n.settingsView(c, opacity)
			case paneEmoji:
				n.emojiView(c, n.mainCharacters(), toolbar)
			case paneTags:
				n.tagLibraryView(c, toolbar, &tagQueryFocused)
			default:
				n.historyLayout(c, toolbar, func() float32 { return size.Get().Width })
			}
		})
	})
	ui.Show(func() bool { return presentation.status.Get().notice != "" }, func() {
		ui.Text(func() string { return presentation.status.Get().notice }).
			Style(style.Padding(4, 8), style.TextColor(style.Palette.TextMuted))
	})
	ui.Show(func() bool { return presentation.status.Get().failed && presentation.pane.Get() == paneHistory }, func() {
		ui.Row().Style(style.Padding(8), style.Align(style.Center), style.Gap(8)).Children(func() {
			ui.Text(n.text("native_service_unavailable")).Style(style.Grow(1), style.TextColor(style.Palette.Danger))
			n.mainInputs().Button(c, controls.CommandOptions{Label: n.text("common_retry")}).OnClick(n.viewAction(func() { n.prepare(n.resume) }))
		})
	})
	ui.Dynamic(func() {
		presentation.pane.Get()
		n.historyShortcuts(&tagQueryFocused)
	})
	ui.Dynamic(func() { n.drawNativeDialogs(c, presentation.dialogs.Get()) })
}

func (n *nativeMain) nativeHeaderChrome(state nativeWindowChrome) patterns.ToolbarOptions {
	pinIcon, pinLabel := controls.Glyph("Pin"), n.text("native_keep_on_top")
	if state.pinned {
		pinIcon = controls.Glyph("PinOff")
	}
	if platform.NativeWayland() {
		pinLabel = n.text("wayland_keep_window_visible")
		if state.pinned {
			pinLabel = n.text("unpin")
		}
	}
	pin := patterns.ToolbarAction{Icon: pinIcon, Label: pinLabel, Active: state.pinned, Disabled: state.lockPin, Run: n.viewAction(n.togglePin)}
	close := patterns.ToolbarAction{Icon: controls.Glyph("X"), Label: n.text("hide"), Run: n.viewAction(n.hideWindow)}
	chrome := patterns.ToolbarOptions{Title: "DezirClip", Actions: []patterns.ToolbarAction{pin}, Draggable: true}
	back := func(title string, disabled bool, run func()) {
		chrome.Title = title
		chrome.Leading = &patterns.ToolbarAction{Icon: controls.Glyph("ChevronLeft"), Label: n.text("native_back"), Disabled: disabled, Run: n.viewAction(run)}
	}
	switch state.pane {
	case paneSettings:
		back(n.text("settings"), state.locked, n.closeSettings)
		close.Run, close.Label, close.Disabled = n.viewAction(n.closeSettings), n.text("common_close"), state.locked
	case paneEmoji:
		back(n.text("emoji_tab"), state.busy, n.closeEmoji)
	case paneTags:
		back(n.text("tag_manager", "Tag manager"), state.busy, n.closeTagLibrary)
	default:
		chrome.Actions = append(chrome.Actions, patterns.ToolbarAction{Icon: controls.Glyph("Trash2"), Label: n.text("clear_history"),
			Disabled: state.lockClear, Run: n.viewAction(n.openClearHistory)})
		if state.showTags {
			chrome.Actions = append(chrome.Actions, patterns.ToolbarAction{Icon: controls.Glyph("Tag"), Label: n.text("tags"),
				Disabled: state.busy, Run: n.viewAction(n.openTagLibrary)})
		}
		if state.showEmoji {
			chrome.Actions = append(chrome.Actions, patterns.ToolbarAction{Icon: controls.Glyph("Smile"), Label: n.text("emoji_tab"),
				Disabled: state.busy, Run: n.viewAction(n.openEmoji)})
		}
		chrome.Actions = append(chrome.Actions, patterns.ToolbarAction{Icon: controls.Glyph("Settings"), Label: n.text("settings"), Run: n.viewAction(n.openSettings)})
	}
	chrome.Actions = append(chrome.Actions, close)
	return chrome
}

func (n *nativeMain) mainDialogs() *patterns.Dialogs {
	return n.desktopStyles().Dialogs()
}

func (n *nativeMain) drawNativeDialogs(c *ui.Context, dialogs nativeWindowDialogs) {
	if request := dialogs.clear; request != nil {
		n.confirmNativeCommand(c, n.mainDialogs(), n.text("clear_confirm_title"), n.text("clear_confirm_message"), n.text("common_cancel"),
			n.text("common_confirm"), n.viewAction(func() { n.clearHistory(request) }),
			n.viewAction(func() { n.history.CancelClear(request) }))
	}
	if dialogs.tags != nil {
		n.tagEditorView(c, n.mainDialogs(), dialogs.tags)
	}
	if tags := n.tagLibrary; tags != nil {
		if dialogs.entryDelete != nil {
			n.tagEntryDeleteDialog(c, n.mainDialogs(), tags)
		}
		if dialogs.tagDialog != nil {
			n.tagLibraryDialog(c, n.mainDialogs(), tags)
		}
		if dialogs.tagBatch != nil {
			n.tagBatchDialog(c, n.mainDialogs(), tags)
		}
	}
	if dialogs.backup != nil {
		n.backupView(c, n.mainDialogs(), dialogs.backup)
	}
	if dialogs.themePreview != nil {
		n.drawThemeFilePreview(c, dialogs.themePreview)
	}
	if dialogs.editor != nil {
		n.entryEditorView(c, n.mainInputs(), dialogs.editor)
	}
	if dialogs.qr != nil {
		n.qrView(c, n.mainDialogs(), dialogs.qr)
	}
	if dialogs.privacy != nil {
		n.privacyDialogView(c, n.mainDialogs(), dialogs.privacy)
	}
	if reset := dialogs.reset; reset != nil {
		n.confirmNativeCommand(c, n.mainDialogs(), n.text("reset_defaults"), n.text("reset_confirm"), n.text("common_cancel"),
			n.text("common_confirm"), n.viewAction(func() { n.confirmSettingsReset(reset) }),
			n.viewAction(func() { n.preferenceController.CancelReset(reset) }))
	}
	if dialogs.gnomeConfirm {
		n.confirmNativeCommand(c, n.mainDialogs(), n.text("wayland_gnome_title"), n.text("wayland_gnome_confirm"), n.text("common_cancel"),
			n.gnomeLabel(n.gnomeSetup.state), n.viewAction(func() { n.runGnomeSetup("enable") }),
			n.viewAction(func() { n.gnomeSetup.confirming = false }))
	}
	if dialogs.restartExplorer {
		n.confirmNativeCommand(c, n.mainDialogs(), n.text("restart_explorer_title"), n.text("restart_explorer_confirm"), n.text("common_cancel"),
			n.text("common_confirm"), n.viewAction(n.confirmWinV), n.viewAction(n.winV.CancelConfirmation))
	}
	if candidate, pending := n.updater.Confirmation(); pending && dialogs.updateVersion != "" {
		n.confirmNativeCommand(c, n.mainDialogs(), n.text("updater_confirm_title")+" v"+dialogs.updateVersion, n.text("updater_confirm_message"),
			n.text("updater_cancel"), n.text("updater_confirm_install"), n.viewAction(func() { n.installUpdate(candidate) }),
			n.viewAction(n.updater.CancelConfirmation))
	}
}

func (n *nativeMain) confirmNativeCommand(c *ui.Context, kit *patterns.Dialogs, title, message, cancel, accept string, confirm, dismiss func()) {
	open := ui.NewSignal(true)
	confirmed := false
	n.nativeConfirmation(c, kit, open, patterns.ConfirmationDialog, controls.ConfirmationOptions{
		DialogOptions: controls.DialogOptions{Title: title},
		Message:       message, CancelLabel: cancel, ConfirmLabel: accept,
		OnConfirm: func() {
			confirmed = true
			open.Set(false)
			confirm()
		},
	})
	ui.Watch(open.Get, func(visible, _ bool) {
		if !visible && !confirmed {
			dismiss()
		}
	})
}

// Only V2 uses the portable confirmation without the full dialog layout.
func (n *nativeMain) nativeConfirmation(c *ui.Context, dialogs *patterns.Dialogs, open *ui.Signal[bool], layout patterns.DialogLayout, options controls.ConfirmationOptions) {
	if kit := n.portableOnlyKit(); kit != nil {
		kit.Confirmation(c, open, options)
		return
	}
	dialogs.Confirmation(c, open, patterns.ConfirmationOptions{
		DialogViewOptions: patterns.DialogViewOptions{
			Title: options.Title, CloseLabel: options.CloseLabel, Busy: options.Busy, Layout: layout,
		},
		Message: options.Message, CancelLabel: options.CancelLabel, ConfirmLabel: options.ConfirmLabel,
		Confirm: options.OnConfirm,
	})
}

func (n *nativeMain) historyView(c *ui.Context, toolbar *patterns.Toolbar, width func() float32, grids ...historyGrid) {
	grid := historyGrid{columns: 1}
	if len(grids) > 0 {
		grid = grids[0]
	}
	n.gridColumns = grid.columns
	state := n.presentation.status
	if runtime.GOOS == "darwin" {
		n.macPasteWarning(c)
		n.macCaptureRecovery(c)
	} else {
		ui.Show(func() bool { value := state.Get(); return value.sourcePaused && !value.private }, func() {
			ui.Text(n.text("source_filters_paused")).Role(ui.RoleStatus).Key("source-capture-paused").
				Style(style.Width(style.Fill), style.Padding(4, 8), style.Wrap(true), style.TextColor(style.Palette.TextMuted))
		})
	}
	ui.Show(func() bool { return state.Get().private }, func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Padding(4, 8), style.Align(style.Center)).Children(func() {
			ui.Text(n.text("privacy_session_active")).Style(style.TextColor(style.Palette.TextMuted), style.Grow(1), style.Wrap(true))
			n.mainInputs().Button(c, controls.CommandOptions{Label: n.text("privacy_session_end")}).
				Disabled(func() bool { value := state.Get(); return !value.connected || value.busy }).
				OnClick(n.viewAction(func() { n.changePrivateSession(false) }))
		})
	})
	ui.Show(func() bool { value := state.Get(); return value.canImport && !value.private }, func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Wrap(true), style.Padding(4, 8)).Children(func() {
			n.mainInputs().Button(c, controls.CommandOptions{Label: n.text("wayland_import_clipboard")}).
				Tooltip(n.text("wayland_import_clipboard_hint")).
				Disabled(func() bool { value := state.Get(); return value.importBusy || !value.connected }).
				OnClick(n.viewAction(n.importForegroundClipboard))
			ui.DynamicOn(func() string { return state.Get().gnome.state }, func(stage string) {
				if stage == "" || stage == "unavailable" {
					return
				}
				label := n.text("wayland_gnome_auto")
				if stage == "pending_login" {
					label = n.text("wayland_gnome_login")
				}
				n.mainInputs().Button(c, controls.CommandOptions{Label: label}).
					Tooltip(n.gnomeHint(stage)).
					Disabled(func() bool { return state.Get().gnome.busy || !state.Get().connected }).
					OnClick(n.viewAction(func() { n.gnomeAction(true) }))
			})
		})
		ui.Show(func() bool { return state.Get().gnome.explain }, func() {
			ui.Text(func() string { return n.gnomeHint(state.Get().gnome.state) }).Role(ui.RoleStatus).
				Style(style.Width(style.Fill), style.Padding(4, 8), style.Wrap(true), style.TextColor(style.Palette.TextMuted))
		})
	})
	n.drawHistoryRows(c, toolbar, func() float32 {
		value := width()
		if n.presentation.surface.Get().bordered {
			value -= 2
		}
		return max(0, value)
	}, grid)
}

type nativeHistoryCards struct {
	*patterns.Cards
	commands func(*ui.Context, []patterns.ToolbarAction) *patterns.CardCommands
}

func (n *nativeMain) historyCards(compact bool) nativeHistoryCards {
	styles := n.desktopStyles()
	// V3 compact text already has a line limit. A second, fixed DIP cap
	// cuts through the last line when the theme or user picks a tall font.
	// Keep the line limit and let the renderer measure complete lines.
	if active := n.importedTheme; compact && active != nil && active.skin != nil && active.layout != nil {
		if appearance, err := active.skin.Appearance(n.mode); err == nil {
			look := appearance.Cards()
			if look.CompactContent.MaxHeight > 0 && look.CompactContent.MaxLines > 0 {
				look.CompactContent.MaxHeight = 0
				opts := n.desktopOptions()
				host := patterns.CardHost{InterfaceFont: opts.InterfaceFont, MonospaceFont: opts.MonospaceFont, SurfaceOpacity: opts.SurfaceOpacity}
				return nativeHistoryCards{patterns.NewCards(look, host).WithSkinRecipe(n.portableThemeKit()), styles.CardCommands}
			}
		}
	}
	return nativeHistoryCards{styles.Cards(), styles.CardCommands}
}

func (n *nativeMain) drawHistoryRows(c *ui.Context, toolbar *patterns.Toolbar, width func() float32, grid historyGrid) {
	columns := grid.columns
	order := grid.order()
	cards := n.historyCards(grid.branch.Compact(n.preferences["app.compact_mode"]))
	presentation := n.presentation
	busy := ui.NewMemo(func() bool { return presentation.status.Get().busy })
	palette := c.Theme()
	listTheme := *palette
	listTheme.Accent, listTheme.SurfaceHover, listTheme.SurfacePressed = style.Transparent, style.Transparent, style.Transparent
	listTheme.AccentText = palette.Text
	loadingLabel := n.text("common_loading", "Loading…")
	loading := func() bool { presentation.history.Get(); return n.history.Reading() }
	ui.Column().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0)).Children(func() {
		options := patterns.VirtualListOptions{
			Label: n.text("native_clipboard_history"), ListTheme: &listTheme,
			Items: func() []any {
				presentation.history.Get()
				ids := make([]any, n.history.Count())
				for index := range ids {
					ids[index] = n.history.IDAt(index)
				}
				return ids
			},
			Empty: func() {
				ui.Text(func() string {
					if loading() {
						return loadingLabel
					}
					return n.text("no_records", "No clipboard entries")
				}).Style(style.Padding(16), style.TextColor(palette.TextMuted))
			},
			Page: func() patterns.VirtualListPage {
				page := patterns.VirtualListPage{
					Key:       patterns.PageKey{Revision: n.history.Generation(), Position: uint64(n.history.Count())},
					OnRequest: n.loadPage,
					DrawStatus: func(phase patterns.PagePhase, _ func()) {
						label := n.text("tag_load_more", "Load more…")
						if phase == patterns.PageLoading {
							label = loadingLabel
						}
						ui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.Center), style.Padding(20)).Children(func() {
							ui.Text(label).Style(style.FontSize(12), style.TextColor(palette.TextMuted), style.Opacity(0.6))
						})
					},
				}
				if loading() {
					page.Phase = patterns.PageLoading
				} else if n.history.HasMore() && !n.history.Failed() {
					page.Phase = patterns.PageReady
				}
				return page
			},
		}
		draw := func(index int, selected func() bool, cardWidth float32, first bool) {
			busy.Get()
			presentation.historyLayout.Get()
			n.drawHistoryRow(c, cards, index, selected, cardWidth, first, grid, order)
		}
		var viewport, element ui.Element
		if columns > 1 {
			masonry := n.mountHistoryMasonry(grid, options, draw)
			viewport, element = masonry.Element, masonry.Element
		} else {
			options.Row = func(cell ui.ListRow) {
				ui.Dynamic(func() {
					presentation.history.Get()
					index := cell.Index()
					if index < 0 || index >= n.history.Count() {
						return
					}
					row := presentation.mountHistoryRow(n.history.IDAt(index))
					ui.Dynamic(func() {
						row.Get()
						first, _ := n.list.vertical.List.Visible()
						draw(index, cell.Selected, width(), index == first)
					})
				})
			}
			viewport = patterns.VirtualList(&n.list.vertical, options)
			vertical := n.list.vertical.List
			n.list.List = vertical
			element = vertical.Element
			if n.ruledLayout() {
				// The card owns its fill and ink, even when the list has focus.
				vertical.SelectionColor(style.Transparent)
			}
			// The selected card and its actions show keyboard focus. An additional
			// ring around the clipped viewport leaves a line across the header.
			element.FocusRing(false)
			vertical.Style(style.Gap(func() float32 {
				presentation.historyLayout.Get()
				if n.tagLibrary != nil {
					return 0
				}
				if grid.branch.Compact(n.preferences["app.compact_mode"]) {
					return 2
				}
				return 4
			}))
			vertical.Select(presentation.selected).RowLabel(func(item any) string {
				if index := n.historyIndex(item); index >= 0 {
					return nativeCardSummary(n.history.Row(index), n.language())
				}
				return ""
			}).OnActivate(func(item any) {
				if index := n.historyIndex(item); index >= 0 {
					n.history.SelectIndex(index)
					n.activateSelectedHistory()
					n.syncNativeView()
				}
			})
			vertical.TrackScroll(n.historyScroll)
		}
		list := n.list.List
		ui.Watch(func() uint64 {
			presentation.history.Get()
			if n.history.Count() == 0 {
				return 0
			}
			return presentation.historyLayout.Get()
		}, func(revision, _ uint64) {
			animateNativeChange(element, "history-layout", revision, &n.shownHistoryLayout)
		})
		n.trackHistoryViewport(c)
		ui.Watch(presentation.selected.Get, func(item, _ any) {
			if index := n.historyIndex(item); index >= 0 && index != n.history.SelectedIndex() {
				n.history.SelectIndex(index)
			}
		})
		viewport.OnScroll(n.historyWheel).OnKey(func(event ui.KeyEvent) bool {
			batch := n.activeTagBatch()
			if batch != nil && n.tagBatchKey(batch, event) {
				n.syncNativeView()
				return true
			}
			return n.masonryPageKey(list, event)
		})
		ui.Watch(func() historyVisible {
			presentation.history.Get()
			if grid, ok := list.(*historyMasonry); ok {
				return grid.visible.Get()
			}
			n.historyScroll.Y()
			n.historyScroll.MaxY()
			first, end := list.Visible()
			return historyVisible{masonrySpan: masonrySpan{first, min(n.history.Count(), end)}}
		}, func(bounds, _ historyVisible) {
			n.pruneProtectedRows(bounds.first, bounds.end-1)
			n.pruneOCRPreview(bounds.first, bounds.end-1)
		})
		ui.Watch(presentation.focusList.Get, func(focus, _ bool) {
			if focus && (n.activeTagBatch() == nil || n.history.SelectedIndex() < 0 || n.history.SelectedIndex() >= n.history.Count()) {
				list.Focus()
				n.focusList = false
				presentation.focusList.Set(false)
			}
		})
		if n.preferences["app.show_scroll_top_button"] != "false" {
			ui.Show(func() bool { return n.historyScroll.Y() > 0 }, func() {
				toolbar.ScrollToTopButton(c, n.text("scroll_to_top", "Scroll to top")).
					Style(style.Position(style.Absolute), style.Right(16), style.Bottom(16)).
					OnClick(func() { list.ScrollTo(0, style.Start) })
			})
		}
	})
}

func (n *nativeMain) historyIndex(item any) int {
	id, ok := item.(int64)
	if !ok {
		return -1
	}
	for index := range n.history.Count() {
		if n.history.IDAt(index) == id {
			return index
		}
	}
	return -1
}

func (n *nativeMain) drawHistoryRow(c *ui.Context, cards nativeHistoryCards, index int, selected func() bool, width float32, first bool, grid historyGrid, order patterns.CardOrder) {
	generation := n.history.Generation()
	if index < 0 || index >= n.history.Count() {
		return
	}
	row := n.history.Row(index)
	if nativeConcealed(row) {
		n.revealTaggedRow(row, generation)
	}
	batch := n.activeTagBatch()
	protected := n.protectedBody(row)
	if batch != nil && n.disclosure.BatchAt(n.protectionScope(generation)) == nil {
		protected = nil
	}
	summary, placeholder := n.cardPresentation(row, protected)
	contentVisible := !nativeConcealed(row) || protected != nil
	compact := grid.branch.Compact(n.preferences["app.compact_mode"])
	itemSize, tagSize := nativeItemSize.value(n.preferences), nativeTagSize.value(n.preferences)
	options := patterns.ContentCardOptions{
		Order:   order,
		Heading: row.SourceApp, Detail: time.UnixMilli(row.Timestamp).Format("15:04"), Summary: summary,
		Placeholder: placeholder, Marked: row.IsPinned, Compact: compact, Muted: !contentVisible,
		Match: n.history.Filter().Query, TextSize: float32(itemSize), Width: width,
		Rich: n.cardRichText(row, protected), Media: n.cardBody(c, cards.Cards, row, protected, compact, float32(itemSize)),
		Badges: n.cardTags(row.Tags), BadgeSize: float32(tagSize),
	}
	if active := n.importedTheme; compact && active != nil {
		options.TextFont = active.cardFont
	}
	if !compact && !nativeConcealed(row) && (runtime.GOOS != "darwin" || row.SourceApp != "" && row.SourceApp != "Manual") {
		options.Leading = n.cardSourceIcon(row)
	}
	indexed := compact && n.ruledLayout() && order.Valid()
	var description string
	if batch != nil {
		if indexed {
			description = compactTicket(&options, index, nil)
		}
		tags := n.tagLibrary
		toggle := func() { n.toggleTagBatchRow(batch, row.Id, generation) }
		selectionLabel := summary
		if selectionLabel == "" {
			selectionLabel = placeholder
		}
		ui.Column().Style(style.Width(style.Fill)).OnShortcut(0, ui.KeyEnter, toggle).Children(func() {
			card := cards.SelectableItemCard(c, options, controls.RowSelection{
				TargetLabel: selectionLabel, Label: n.text("tag_select_entry") + ": " + selectionLabel,
				Checked:    func() bool { tags.watch(); return batch.model.Includes(row.Id) },
				Disabled:   func() bool { n.presentation.status.Get(); return row.Id <= 0 || !n.tagBatchReady(batch) },
				Focus:      func() bool { return n.presentation.focusList.Get() && selected() },
				OnToggle:   toggle,
				OnNavigate: func(key ui.Key) { n.navigateTagBatchRow(index, key); n.syncNativeView() },
			})
			if indexed {
				card.Description(description)
			}
			if order.Valid() {
				card.Style(style.Overflow(style.ClipX))
			}
		})
		return
	}
	options.Actions = cards.commands(c, n.historyCardActions(row, generation, contentVisible))
	status, details := n.cardOCR(c, cards.Cards, row, protected, generation)
	options.Selected, options.First = selected(), first
	options.MetaTrailing, options.Details = status, details
	reorderPins := n.canReorderVisiblePins()
	options.Reorder = n.pinReorderGrip(row, index, generation, reorderPins, func() {
		n.hover.reset()
		n.closePreview()
	})
	var hoverTarget ui.Element
	var hot *ui.Signal[bool]
	if indexed {
		hot = ui.NewSignal(false)
		description = compactTicket(&options, index, func() bool {
			// The list owns arrow-key selection. A card or a command
			// inside it can also take focus independently, e.g. via Tab.
			return hot.Get() || hoverTarget.FocusWithin() ||
				options.Selected && n.list.List != nil && n.list.List.FocusVisible()
		})
	}
	var pasteForeground historyPasteSelection
	passivePointer := n.shell != nil && n.shell.passivePointer && n.window != nil
	options.Activate = n.viewAction(func() {
		paste := pasteForeground
		pasteForeground = nil
		if !n.fileGesture.takeClick(row.Id) {
			n.rowActionWithPaste(row, generation, history.Paste, paste)
			n.resetPreviewSelection()
		}
	})
	var card ui.Element
	buildCard := func() {
		if n.tagLibrary != nil {
			card = cards.InsetItemCard(c, options)
		} else {
			card = cards.ItemCard(c, options)
		}
		if indexed {
			card.Description(description)
		}
		if order.Valid() {
			card.Style(style.Overflow(style.ClipX))
		}
	}
	if compact {
		hoverTarget = ui.Box().Style(style.Width(style.Fill)).PassThrough(true)
		hoverTarget.Children(buildCard)
	} else {
		buildCard()
		hoverTarget = card
	}
	if reorderPins && row.Id > 0 && row.IsPinned {
		n.pinDropTarget(c, card, row, generation)
	}
	n.entryMenu(c, card, row, generation)
	if passivePointer && runtime.GOOS == "darwin" {
		// A nonactivating NSPanel can be clicked after changing editors.
		// Bind the actual foreground process on press, before dispatch.
		card.OnPointer(func(event ui.PointerEvent) {
			if event.Kind == ui.PointerPress && event.Button == 0 {
				n.capturePassiveTarget()
			}
		})
	} else if passivePointer {
		var pressed bool
		var foreground uintptr
		current := func() uintptr { return platform.ExternalForeground(n.window) }
		card.OnPointer(func(event ui.PointerEvent) {
			if event.Button != 0 {
				return
			}
			switch event.Kind {
			case ui.PointerPress:
				pressed = !platform.WindowFocused(n.window)
				if pressed {
					foreground = current()
				}
			case ui.PointerRelease:
				if pressed {
					pasteForeground = n.actions.target.ForegroundSelection(foreground, current)
					// The card's click follows this release in the same input turn.
					c.Post(func() { pasteForeground = nil })
				}
				pressed = false
			case ui.PointerCancel:
				pressed = false
				pasteForeground = nil
			}
		})
	}
	if nativeFileCard(row) && contentVisible {
		card.OnPointer(func(event ui.PointerEvent) { n.fileCardPointer(event, row, generation) })
	}
	hoverTarget.OnHover(func(hovered bool) {
		if hot != nil {
			hot.Set(hovered)
		}
		if hovered {
			n.hoverPreview(row, generation, card.Bounds())
		} else if n.hover.row.Id == row.Id {
			n.hoverPreview(protocol.DesktopEntry{}, generation, ui.Rect{})
		}
	})
	ui.Watch(func() ui.Rect {
		if selected() {
			size := card.Size().Get()
			if size.Width > 0 && size.Height > 0 {
				return card.Bounds()
			}
		}
		return ui.Rect{}
	}, func(bounds, _ ui.Rect) {
		if n.keyboard && bounds.W > 0 && bounds.H > 0 {
			n.previewKeyboardRow(row, generation, bounds)
		}
	})
}

func (n *nativeMain) historyCardActions(row protocol.DesktopEntry, generation uint64, visible bool) []patterns.ToolbarAction {
	pinIcon, pinLabel := controls.Glyph("Pin"), n.text("pin", "Pin entry")
	if row.IsPinned {
		pinIcon, pinLabel = controls.Glyph("PinOff"), n.text("unpin", "Unpin entry")
	}
	actions := make([]patterns.ToolbarAction, 0, 6)
	if entryedit.SupportsKind(row.ContentType) && visible {
		actions = append(actions, patterns.ToolbarAction{Icon: controls.Glyph("Pencil"), Label: n.text("edit_item"),
			Disabled: !n.canOpenHistoryDialog(), Run: n.viewAction(func() { n.editHistoryEntry(row, generation) })})
	}
	if nativeConcealed(row) {
		action := n.protectedRowAction(row, generation)
		action.Run = n.viewAction(action.Run)
		actions = append(actions, action)
	}
	return append(actions,
		patterns.ToolbarAction{Icon: controls.Glyph("ExternalLink"), Label: n.text("open"), Disabled: n.mutating || !visible || row.Id == 0 || row.Id < 0 && runtime.GOOS != "darwin",
			Run: n.viewAction(func() { n.rowAction(row, generation, history.Open) })},
		patterns.ToolbarAction{Icon: pinIcon, Label: pinLabel, Active: row.IsPinned, Disabled: n.mutating,
			Run: n.viewAction(func() { n.rowAction(row, generation, history.TogglePin) })},
		patterns.ToolbarAction{Icon: controls.Glyph("Tag"), Label: n.text("native_edit_tags"), Active: len(row.Tags) != 0, Disabled: !n.canOpenHistoryDialog(),
			Run: n.viewAction(func() { n.editTags(row, generation) })},
		patterns.ToolbarAction{Icon: controls.Glyph("X"), Label: n.text("delete", "Delete entry"), Disabled: n.mutating,
			Run: n.viewAction(func() { n.requestRowDeletion(row, generation) })},
	)
}
