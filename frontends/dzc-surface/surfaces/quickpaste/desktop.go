package quickpaste

import (
	"context"
	"errors"
	"github.com/MoeForge/moego/json"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/skinlayout"
	"log"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/quickpaste"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/windowappearance"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
)

type desktopPresenter struct {
	owner             *client.Client
	connection        *client.Client
	ticket            protocol.QuickTicket
	shortcut          string
	notice            bool
	record            func(string) bool
	insertFailed      func()
	layer             func(bool)
	refreshAppearance func()
	placeAtCursor     func(*mygo.Window)
	opening           bool
	unavailable       string
	request           uint64
	shown             time.Time
}

// NewDesktopPanel runs on the MyGo UI thread. The standalone Desktop owns
// this native window and the connection that identifies its process to Rust.
func NewDesktopPanel(owner *client.Client, placeAtCursor func(*mygo.Window)) *Panel {
	p := &Panel{local: &desktopPresenter{owner: owner, placeAtCursor: placeAtCursor}, mode: "light", locale: "zh-CN", opacity: 1}
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		p.stopping = true
		p.ClearShortcut()
		p.releaseDesktopDisplay()
	})
	p.RefreshShortcut()
	return p
}

// SetLayerListener tells the resident when the visible picker needs
// precedence over a pinned layer-shell history window. UI thread only.
func (p *Panel) SetLayerListener(changed func(bool)) {
	p.local.layer = changed
}

func (p *Panel) desktopTitle() string {
	if runtime.GOOS == "darwin" {
		return "DezirClip " + p.word("title")
	}
	return "DezirClip 快速粘贴"
}

func (p *Panel) prepareDesktopWindow() {
	p.lastInput = ringInput{}
	p.window = mygo.NewWindow(mygo.WindowOptions{Title: p.desktopTitle(), Width: 560, Height: 440,
		MinWidth: ringTabThickness, MinHeight: ringTabThickness,
		Hidden: true, Panel: true, Frameless: true, Transparent: true, DisableResize: true, DisableShadow: p.ringLayout, Content: ui.View(p.windowContent())})
	p.passivePointer = platform.EnablePassivePanel(p.window)
	p.applyMaterial()
	window := p.window
	window.OnMove(func() { p.scheduleRingDock(window) })
	p.window.OnClose(func(e *mygo.CloseEvent) {
		if !p.stopping {
			e.PreventDefault()
			p.dismiss("cancel")
		}
	})
	p.window.OnBlur(func() {
		if p.window != window || p.ringExpanded != nil || p.keepRingDuringDrag(window) {
			return
		}
		const settle = 150 * time.Millisecond
		if delay := settle - time.Since(p.local.shown); delay > 0 {
			request := p.local.request
			time.AfterFunc(delay, func() {
				mygo.RunOnMain(func() {
					if !p.stopping && request == p.local.request && window == p.window && p.ringExpanded == nil && !window.IsFocused() {
						p.dismiss("blur")
					}
				})
			})
		} else {
			p.dismiss("blur")
		}
	})
}

func (p *Panel) preferences() (protocol.QuickPreferences, error) {
	var pref protocol.QuickPreferences
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	read := func() error {
		return p.local.owner.DesktopCall(ctx, protocol.MethodDesktopQuickPreferences, protocol.EmptyParams{}, "QuickPreferences", &pref)
	}
	err := read()
	var remote *client.RemoteError
	if errors.As(err, &remote) && remote.Code == protocol.WireErrorCodeBusy {
		err = read()
	}
	return pref, err
}

func (p *Panel) SetShortcutRecorder(record func(string) bool) { p.local.record = record }

func (p *Panel) SetInsertFailureListener(listener func()) { p.local.insertFailed = listener }

func (p *Panel) SetAppearanceRefresher(refresh func()) { p.local.refreshAppearance = refresh }

// SetAppearance keeps the per-window picker styles alongside the palette.
func (p *Panel) SetAppearance(appearance theme.Appearance, look theme.PickerAppearance, font string, recipe *controls.Kit, frame windowappearance.Frame) {
	if !appearance.Valid() {
		return
	}
	materialChanged := !p.frame.SameGeometry(frame) || p.mode != appearance.Mode
	p.frame = frame
	p.appearance = &appearance
	p.squarePicker = look.Frame.Square && recipe == nil
	p.picker = patterns.NewPickerSurface(look, appearance.Tokens, font, recipe)
	p.mode, p.locale, p.opacity = appearance.Mode, appearance.Locale, appearance.Opacity
	if p.local != nil && runtime.GOOS == "darwin" && p.window != nil && !p.window.IsDestroyed() && p.window.Title() != p.desktopTitle() {
		p.window.SetTitle(p.desktopTitle())
	}
	p.syncScene()
	if materialChanged && p.window != nil && !p.window.IsDestroyed() {
		p.applyMaterial()
	}
}

func (p *Panel) HasShortcut() bool { return p.local != nil && p.local.shortcut != "" }

func (p *Panel) RegisteredShortcut() string {
	if p.local == nil {
		return ""
	}
	return p.local.shortcut
}

func (p *Panel) ClearShortcut() {
	if p.HasShortcut() {
		platform.UnregisterShortcut(p.local.shortcut)
		p.local.shortcut = ""
	}
}

func (p *Panel) RefreshShortcut() error {
	if p.stopping {
		return errors.New("QuickPasteStopping")
	}
	pref, err := p.preferences()
	if err != nil {
		log.Print("Quick paste settings unavailable")
		return err
	}
	hotkey := pref.Hotkey
	if !pref.Enabled {
		hotkey = ""
		p.local.request++
		p.local.opening = false
		if p.model.Visible {
			p.dismiss("cancel")
		}
		p.releaseDesktopDisplay()
	}
	if hotkey == p.local.shortcut {
		return nil
	}
	if hotkey != "" {
		if err := platform.RegisterShortcut(hotkey, func() {
			if p.local.record == nil || !p.local.record(hotkey) {
				p.toggleDesktop(hotkey)
			}
		}); err != nil {
			log.Printf("Quick paste shortcut unavailable: %v", err)
			return err
		}
	}
	if p.local.shortcut != "" {
		platform.UnregisterShortcut(p.local.shortcut)
	}
	p.local.shortcut = hotkey
	return nil
}

func (p *Panel) ShowDesktop() {
	p.toggleDesktop("")
}

func (p *Panel) toggleDesktop(shortcut string) {
	if p.stopping || p.local == nil {
		return
	}
	if p.model.Visible || p.local.unavailable != "" {
		p.dismiss("cancel")
		return
	}
	if p.local.opening {
		return
	}
	p.local.request++
	request := p.local.request
	p.local.opening = true
	if p.local.refreshAppearance != nil {
		p.local.refreshAppearance()
	}
	go p.openDesktop(request, shortcut)
}

func (p *Panel) openDesktop(request uint64, shortcut string) {
	pref, err := p.preferences()
	// Ignore an obsolete key after rebinding. Explicit launcher/tray actions
	// still need an explanation when Quick Paste is switched off.
	if err == nil && shortcut != "" && (!pref.Enabled || pref.Hotkey != shortcut) {
		mygo.RunOnMain(func() {
			if !p.stopping && p.local.request == request {
				p.local.opening = false
				_ = p.RefreshShortcut()
			}
		})
		return
	}
	var host *client.Client
	var ticket protocol.QuickTicket
	disabled := err == nil && !pref.Enabled
	if err == nil && !disabled {
		host, ticket, err = p.beginDesktopDisplay()
	}
	mygo.RunOnMain(func() {
		if p.stopping || p.local.request != request {
			if host != nil {
				host.Close()
			}
			return
		}
		p.local.opening = false
		p.singleRing = err == nil && !disabled && pref.Layout != nil && *pref.Layout == "single-ring"
		ring := p.singleRing || err == nil && !disabled && pref.Layout != nil && *pref.Layout == "ring"
		oldOutline := p.outline
		p.outline = nil
		if !ring && err == nil && !disabled && pref.Window != nil {
			var outline skinlayout.Shape
			if json.Unmarshal(*pref.Window, &outline) == nil {
				p.outline = &outline
			}
		}
		ringChanged := ring != p.ringLayout || oldOutline != p.outline
		p.ringLayout, p.ring, p.ringDock = ring, nil, ""
		if p.window == nil || p.window.IsDestroyed() {
			p.prepareDesktopWindow()
		} else if ringChanged {
			p.applyMaterial()
		}
		p.local.unavailable = ""
		if disabled {
			p.local.unavailable = "disabled"
		} else if err != nil {
			p.local.unavailable = "unavailable"
			log.Printf("Quick paste could not open: %v", err)
		} else {
			p.local.connection, p.local.ticket = host, ticket
			p.model.Show(host.Hello().SessionId, ticket.Token, ticket.State)
			p.model.ShowNotice, p.local.notice = p.local.notice, false
		}
		present := func() {
			if p.ringLayout {
				p.setRingSlots()
			}
			p.syncRows()
			p.syncRingGeometry()
			p.syncScene()
			p.local.shown = time.Now()
			if p.passivePointer {
				p.window.ShowInactive()
			} else {
				p.window.Show()
				p.window.Focus()
			}
			if p.local.layer != nil && platform.IsLayerShell(p.window) {
				p.local.layer(true)
			}
			// On X11 a window manager can replace the initial position when it
			// maps a hidden window. Repeat the request on the mapped surface,
			// before returning to the event loop or handling a pointer gesture.
			if runtime.GOOS == "linux" && !platform.NativeWayland() && !p.ringLayout {
				p.local.placeAtCursor(p.window)
			}
			if host != nil {
				p.watchDesktopDisplay(host, ticket)
			}
		}
		if p.ringLayout {
			p.ringFullSlots, p.ringHalfSlots = pref.FullSectors, pref.HalfSectors
			if platform.NativeWayland() {
				p.window.SetContentSize(440, 440)
				platform.CenterQuickPaste(p.window)
				if platform.ProbeLayerPointer(func(point mygo.Point, output mygo.Rectangle, found bool) {
					if p.stopping || p.local.request != request || !p.model.Visible {
						return
					}
					if found && output.Width > 0 && output.Height > 0 {
						bounds, dock := ringBounds(point, output)
						p.ringDock = dock
						p.window.SetContentBounds(bounds)
					}
					present()
				}) {
					return
				}
			} else {
				p.placeDesktopRing()
			}
		} else {
			p.window.SetContentSize(560, 440)
			if platform.NativeWayland() {
				platform.CenterQuickPaste(p.window)
			} else {
				p.local.placeAtCursor(p.window)
			}
		}
		present()
	})
}

func (p *Panel) beginDesktopDisplay() (*client.Client, protocol.QuickTicket, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var err error
	for attempt := 0; attempt < 2; attempt++ {
		host, connectErr := p.local.owner.DesktopConnection(ctx)
		if connectErr != nil {
			return nil, protocol.QuickTicket{}, connectErr
		}
		if platform.NativeWayland() {
			var captured protocol.OperationResult
			_ = host.Call(ctx, protocol.MethodDesktopWindowTarget, protocol.WindowTargetParams{}, "OperationResult", &captured)
		}
		var ticket protocol.QuickTicket
		ticket, err = host.BeginQuickPaste(ctx, host.Hello().State)
		if err == nil {
			return host, ticket, nil
		}
		host.Close()
		var remote *client.RemoteError
		if !errors.As(err, &remote) ||
			(remote.Code != protocol.WireErrorCodeHistoryRevisionChanged && remote.Code != protocol.WireErrorCodePrivacyEpochChanged) {
			break
		}
	}
	return nil, protocol.QuickTicket{}, err
}

func (p *Panel) watchDesktopDisplay(host *client.Client, ticket protocol.QuickTicket) {
	window := p.window
	p.query(0)
	displayCtx, stop := context.WithCancel(context.Background())
	p.displayCancel = stop
	go func() {
		events, err := host.DesktopConnection(displayCtx)
		if err != nil {
			window.Update(func() {
				if p.model.Display == ticket.Token {
					p.releaseDesktopDisplay()
				}
			})
			return
		}
		defer events.Close()
		p.watchDisplay(displayCtx, events, ticket.State, ticket.Token, window)
	}()
}

func (p *Panel) finishDesktopDisplay(action quickpaste.Selection, restore bool) {
	host, ticket := p.local.connection, p.local.ticket
	id, state := action.EntryID, action.State
	window := p.window
	// A Wayland session without a data-control manager requires a focused
	// client for a clipboard offer. Only an explicit selection may request it.
	foreground := id != 0 && ticket.ForegroundCopy != nil && *ticket.ForegroundCopy
	if foreground && !window.IsFocused() {
		window.Focus()
	}
	// AppKit can route keyboard input to a nonactivating search panel
	// even though the original editor remains the frontmost application.
	// BeginSelection has already claimed the action, so blur cannot dismiss
	// the ticket a second time. Keep the connection until Rust confirms it.
	if runtime.GOOS == "darwin" && id != 0 && !p.ManualCopy() && window.IsFocused() {
		window.Hide()
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var err error
		var data transfer.Data
		var insert protocol.OperationResult
		if id != 0 && platform.NativeWayland() {
			err = host.Call(ctx, protocol.MethodDesktopWindowCanInsert, protocol.DesktopCopyParams{
				ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch, Id: id, Paste: true,
			}, "OperationResult", &insert)
		}
		switch {
		case err != nil || insert.Performed: // dispatch after unmapping the panel

		case id == 0:
			err = host.DismissQuickPaste(ctx, ticket, restore)
		case foreground:
			var offer protocol.ClipboardOffer
			offer, err = host.QuickClipboardOffer(ctx, ticket, state, id)
			if err == nil {
				data, err = platform.DecodeClipboardOffer(offer)
				// Layer-shell grants keyboard focus asynchronously. Recheck the
				// visible window, display and ticket on the UI thread before writing.
				deadline := time.Now().Add(350 * time.Millisecond)
				for err == nil && ctx.Err() == nil && time.Now().Before(deadline) && window.IsVisible() && !window.IsFocused() {
					time.Sleep(10 * time.Millisecond)
				}
				if err == nil {
					err = ctx.Err()
				}
			}
		default:
			err = host.PasteQuickSelection(ctx, ticket, state, id)
		}
		window.Update(func() {
			if !p.model.IsCurrentAction(action.Display, action.ActionID) {
				return
			}
			if foreground && !insert.Performed && err == nil {
				if !window.IsFocused() || !window.IsVisible() ||
					!quickpaste.SameIdentity(p.model.State, state) {
					err = errors.New("focused quick paste selection changed")
				} else {
					err = mygo.Clipboard.Write(data)
				}
			}
			if err != nil {
				log.Printf("Quick paste action failed: %v", err)
			}
			p.local.notice = id != 0 && err != nil
			if id != 0 && err == nil && platform.NativeWayland() {
				// The compositor returns focus after the panel is unmapped.
				// Keep the authenticated target connection through that handoff.
				p.local.connection = nil
				p.releaseDesktopDisplay()
				request := p.local.request
				go func() {
					defer host.Close()
					ctx, cancel := context.WithTimeout(context.Background(), time.Second)
					defer cancel()
					var pasted protocol.OperationResult
					if insert.Performed {
						err := host.Call(ctx, protocol.MethodDesktopQuickInsert, protocol.QuickPasteParams{
							Token: ticket.Token, Id: id, ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch, ExpectedHistoryRevision: state.HistoryRevision,
						}, "OperationResult", &pasted)
						if err != nil || !pasted.Performed {
							// No clipboard write took place. Avoid a second, potentially
							// duplicate paste and let the user check the editor first.
							mygo.RunOnMain(func() {
								if !p.stopping && request == p.local.request && p.local.insertFailed != nil {
									p.local.insertFailed()
								}
							})
						}
						return
					}
					_ = host.Call(ctx, protocol.MethodDesktopWindowPasteCurrent, protocol.LibraryStateParams{
						ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch,
					}, "OperationResult", &pasted)
				}()
				return
			}
			p.releaseDesktopDisplay()
		})
	}()
}

func (p *Panel) releaseDesktopDisplay() {
	connection := p.local.connection
	p.local.connection = nil
	p.local.ticket = protocol.QuickTicket{}
	p.local.unavailable = ""
	window := p.window
	p.window = nil
	p.hideLocal()
	if window != nil {
		window.Destroy()
		if p.local.layer != nil {
			p.local.layer(false)
		}
	}
	if connection != nil {
		connection.Close()
	}
}
