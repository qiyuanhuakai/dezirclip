// dzc-desktop is the independent MyGo desktop entry point.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/historyhost"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/buildinfo"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	desktopruntime "github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/runtime"
)

//go:embed tray-icon.png
var trayIcon []byte

type History struct {
	actions     *client.Client
	events      *historyhost.EventStream
	target      *desktopruntime.WindowTarget
	diagnostics *desktopDiagnostics
}

type historyRow struct {
	ID      int64  `json:"id"`
	Preview string `json:"preview"`
	Kind    string `json:"kind"`
}
type historyPage struct {
	Rows  []historyRow          `json:"rows"`
	State protocol.RuntimeState `json:"state"`
	More  bool                  `json:"more"`
}

const pageSize = 40

func (h *History) List(ctx context.Context, query string, offset uint32) (historyPage, error) {
	request := protocol.DesktopPageParams{Offset: offset, Limit: pageSize + 1}
	if query != "" {
		request.Query = &query
	}
	var snapshot protocol.BodySnapshot
	host, err := h.actions.DesktopConnection(ctx)
	if err != nil {
		return historyPage{}, err
	}
	defer host.Close()
	if err := host.Call(ctx, protocol.MethodDesktopHistoryPage, request, "BodySnapshot", &snapshot); err != nil {
		return historyPage{}, err
	}
	var entries protocol.DesktopEntries
	if err := host.ReadSnapshot(ctx, snapshot, "DesktopEntries", &entries); err != nil {
		return historyPage{}, err
	}
	page := historyPage{Rows: []historyRow{}, More: len(entries.Entries) > pageSize, State: snapshot.State}
	for _, row := range entries.Entries[:min(pageSize, len(entries.Entries))] {
		page.Rows = append(page.Rows, historyRow{row.Id, row.Preview, row.ContentType})
	}
	return page, nil
}

func (h *History) Copy(ctx context.Context, id int64, state protocol.RuntimeState) error {
	var copied protocol.OperationResult
	err := h.actions.DesktopCall(ctx, protocol.MethodDesktopSurfaceCopy, protocol.DesktopSurfaceCopyParams{EntryId: id, State: state}, "OperationResult", &copied)
	if err == nil && !copied.Performed {
		return client.ErrProtocol
	}
	return err
}

func newHistory(actions *client.Client, diagnostics *desktopDiagnostics, dialEvents func(context.Context) (*client.Client, error)) *History {
	h := &History{actions: actions, target: desktopruntime.NewWindowTarget(actions), diagnostics: diagnostics}
	h.events = historyhost.NewEventStream(dialEvents, func(err error) {
		h.target.Invalidate()
		diagnostics.record("events-reconnect", 0, err)
	}, func(ctx context.Context, err error) {
		if err != nil {
			h.target.Invalidate()
		}
		diagnostics.eventRead(err)
		if err == nil {
			h.target.KeepAlive(ctx)
		}
	})
	return h
}

func (h *History) close() {
	h.events.Close()
	h.target.Close()
}

func (h *History) Changes(ctx context.Context, cursor *uint64) (protocol.EventsResult, error) {
	return h.events.Read(ctx, cursor)
}

func (h *History) CopyEntry(ctx context.Context, params protocol.DesktopCopyParams) (string, error) {
	if params.ServiceInstanceId != h.actions.Hello().State.ServiceInstanceId || params.Id == 0 {
		return "", client.ErrProtocol
	}
	if params.Paste {
		claimed, err := h.target.PasteSelection(ctx, params)
		if !claimed {
			return "target_required", nil
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Host window paste failed: %v\n", err)
			return "", err
		}
		return "completed", nil
	}
	return historyhost.NewEntries(h.actions).Copy(ctx, params)
}

func (h *History) SendEmoji(ctx context.Context, kind, content string, epoch uint64, paste bool) (string, error) {
	params := protocol.WindowEmojiParams{ServiceInstanceId: h.actions.Hello().State.ServiceInstanceId,
		ExpectedEpoch: epoch, Kind: kind, Content: content, Paste: paste}
	return h.sendEmojiOwned(ctx, params)
}

func (h *History) sendEmojiOwned(ctx context.Context, params protocol.WindowEmojiParams) (string, error) {
	if params.Paste {
		claimed, err := h.target.PasteEmoji(ctx, params)
		if !claimed {
			return "target_required", nil
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Host window emoji paste failed: %v\n", err)
			return "", err
		}
		return "completed", nil
	}
	var done protocol.OperationResult
	err := h.actions.DesktopCall(ctx, protocol.MethodDesktopWindowEmoji, params, "OperationResult", &done)
	if err != nil {
		return "", err
	}
	if !done.Performed {
		return "", client.ErrProtocol
	}
	return "completed", nil
}

func runSupervised() error {
	if len(os.Args) == 2 && os.Args[1] == "--profile-choice" {
		return showProfileChoice()
	}
	if len(os.Args) == 2 && os.Args[1] == profileRelaunchArg {
		if !acceptProfileRelaunch(os.Stdin) {
			return nil
		}
		os.Args[1] = "--show"
	}
	if handled, err := prepareElevation(); handled || err != nil {
		return err
	}
	if len(os.Args) == 2 && os.Args[1] == "--build-info" {
		return json.NewEncoder(os.Stdout).Encode(buildinfo.DesktopReport())
	}
	destination, mainWindow := mainLaunchCommand(os.Args[1:])
	minimized := len(os.Args) == 2 && os.Args[1] == "--minimized"
	activation := desktopActivation(os.Args[1:])
	if !platform.NativeWayland() {
		switch activation {
		case quickPasteActivation, sequentialPasteActivation, togglePrivacyActivation, screenshotActivation, regionScreenshotActivation:
			return fmt.Errorf("--%s requires a native Wayland session", activation)
		}
	}
	if len(os.Args) != 1 && !mainWindow && !minimized && activation == "" {
		return fmt.Errorf("unexpected desktop arguments")
	}
	var updateWindowPipe *os.File
	if activation == "show" {
		updateWindowPipe = takeMyGoUpdateWindowPipe()
		if updateWindowPipe != nil {
			defer updateWindowPipe.Close()
		}
	}
	ctx := context.Background()
	bootStarted := time.Now()
	actions, canceled, err := openProfile(ctx, buildinfo.Version, !mainWindow && elevatedInstance == "")
	if canceled {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open desktop Host: %w", err)
	}
	// Retain the authenticated endpoint identity only. Each action or visible
	// session opens its own stream, so idle panels need no keepalive requests.
	actions.Close()
	if elevatedInstance != "" && actions.Hello().State.ServiceInstanceId != elevatedInstance {
		return client.ErrProtocol
	}
	mygo.App.SetName("DezirClip MyGo")
	platform.SetDesktopEntryIdentity()
	if !mainWindow {
		return runResident(actions, minimized, activation, updateWindowPipe)
	}
	if actions.Hello().State.ServiceInstanceId != os.Args[2] {
		return client.ErrProtocol
	}
	desktopTiming("child authentication", bootStarted)
	return runMainWindow(ctx, actions, bootStarted, destination, nil)
}

// Bundled systems keep the menu and the window in the authenticated launcher.
func runMainWindow(ctx context.Context, actions *client.Client, bootStarted time.Time, destination string, attach func(*nativeMain) bool) error {
	diagnostics := newDesktopDiagnostics(actions, "main")
	diagnostics.record("start", 0, nil)
	defer diagnostics.record("run-returned", 0, nil)
	history := newHistory(actions, diagnostics, actions.DesktopConnection)
	defer history.close()
	library := &Library{owner: actions}
	shell := &DesktopShell{diagnostics: diagnostics, resident: residentBridge{output: os.Stdout, grantFocus: grantResidentFocus}}
	preview := &Preview{owner: actions, resident: &shell.resident}
	systemSettings := application.NewSystemSettings(actions)
	defer systemSettings.Close()
	windowSettings := library.reader()
	settings := windowSettings.WindowPreferences(ctx)
	follow := settings.FollowMouse != "false"
	savedWidth, savedHeight := settings.SavedSize()
	sizes := make(chan desktopruntime.WindowSize, 1)
	sizeDone := make(chan struct{})
	go func() {
		defer close(sizeDone)
		desktopruntime.SaveWindowSizes(sizes, func(ctx context.Context, size desktopruntime.WindowSize) error {
			return windowSettings.SaveWindowSize(ctx, uint32(size.Width), uint32(size.Height))
		})
	}()
	defer func() { close(sizes); <-sizeDone }()
	buildWindow := func() {
		if attach != nil {
			settings = windowSettings.WindowPreferences(ctx)
			follow = settings.FollowMouse != "false"
			savedWidth, savedHeight = settings.SavedSize()
		}
		windowStarted := time.Now()
		shell.refreshMemory = installMemoryPolicy(func() bool { return shell.lifecycle.PendingResume() != 0 })
		options := mygo.WindowOptions{Title: "DezirClip", Width: 352, Height: 380, MinWidth: 250, MinHeight: 300,
			Hidden: true, SkipTaskbar: true, DisableMaximize: true, Transparent: true, Vibrancy: mygo.VibrancyMica, TitleBarStyle: mygo.TitleBarHidden, HideWindowButtons: true}
		if runtime.GOOS == "darwin" {
			options.Panel = true
			options.Vibrancy = mygo.VibrancyNone
		}
		if platform.NativeWayland() {
			options.Frameless = true
			options.Panel = platform.SupportsLayerOutput()
		}
		native := &nativeMain{
			shell: shell, library: library, actions: history, preview: preview, system: systemSettings,
			systemDark: mygo.Theme.IsDark(), windows11: shell.PlatformInfo().Windows11,
		}
		options.Content = ui.View(native.windowContent())
		win := mygo.NewWindow(options)
		native.window = win
		shell.passiveReveal = runtime.GOOS == "darwin" || platform.EnablePassivePointer(win)
		shell.passivePointer = shell.passiveReveal || !platform.NativeWayland() && platform.EnablePassivePanel(win)
		if platform.NativeWayland() {
			go func() {
				probe, cancel := context.WithTimeout(ctx, 4*time.Second)
				defer cancel()
				report, err := library.Platform(probe)
				mygo.RunOnMain(func() {
					if ctx.Err() != nil {
						return
					}
					native.waylandPlatformReady = true
					if err == nil && report.NativeWayland {
						native.waylandPlatform = &report
						native.refreshGnomeSetup()
					}
					if native.showSettings && (native.buildDetailsOpen || native.settingsPaneVisible("tools") || native.waylandPlatform.HasWaylandShortcutPortal()) {
						native.syncSettingsView()
						win.Invalidate()
					}
				})
			}()
		}
		shell.nativePrepare = native.prepare
		shell.keepMainAlive = func() bool {
			return native.updater.View().StartingInstall || native.winV.Changing() || native.restartingAdmin
		}
		shell.idleCloseDelay = func() (time.Duration, bool) {
			if native.mutating || native.preferenceController.Reading() || native.history.State().ServiceInstanceId == "" {
				return 0, false
			}
			return idleDestroyDelay(native.preferences["app.idle_destroy_enabled"], native.preferences["app.idle_destroy_seconds"]), true
		}
		win.OnClosed(mygo.Theme.OnUpdated(native.systemAppearanceChanged))
		if err := win.SetIcon(trayIcon); err != nil {
			fmt.Fprintf(os.Stderr, "Window icon unavailable: %v\n", err)
		}
		preview.main = win
		dock := &shell.dock
		dock.window, dock.preview, dock.history = win, preview, history
		dock.show = func() { shell.requestShow(win, false, true, false) }
		dock.observeWaylandMoves()
		dock.configure(settings.EdgeDocking == "true")
		win.OnBlur(func() {
			preview.clear()
			native.hover.reset()
			menuClosed := native.closeMenus()
			concealed := native.clearProtectedRows()
			if native.editor != nil && native.editor.Protected() {
				native.closeEntryEditor()
				concealed = true
			}
			if native.qr != nil && native.qr.Protected() {
				native.closeQR()
				concealed = true
			}
			if native.backup != nil && !platform.WindowFocused(win) {
				concealed = native.backup.ClearPreview() || concealed
			} else {
				native.backupFocusChanged()
			}
			if concealed || menuClosed {
				win.Invalidate()
			}
			focusChanged.Emit(win, false)
			// GTK can report blur before the WM publishes _NET_ACTIVE_WINDOW.
			// Disable click activation now, without revoking keyboard focus.
			if shell.passivePointer && !shell.passiveReveal && shell.dock.dialogs.Load() == 0 {
				platform.EnablePassivePanel(win)
			}
			// A passive shortcut grab alone must not cancel recording.
			if !platform.WindowFocused(win) {
				if native.shortcut != nil {
					native.cancelShortcut()
					win.Invalidate()
				}
				history.target.Invalidate()
				fmt.Fprintln(os.Stdout, "recording-cancel")
			}
		})
		win.OnFocus(func() {
			native.backupFocusChanged()
			if history.target.NeedsCapture() {
				history.target.Capture(ctx)
			}
			fmt.Fprintln(os.Stdout, "focus")
			focusChanged.Emit(win, true)
		})
		win.OnShow(func() {
			native.pauseTheme(false)
			native.updateCardScale(mainWindowScale(win))
			fmt.Fprintln(os.Stdout, "visible")
			shell.lifecycle.CancelIdle()
			dock.hidden = false
			dock.closeTab()
			dock.shown = time.Now()
			dock.syncPolling()
			native.animateBackground()
			visibilityChanged.Emit(win, true)
		})
		win.OnHide(func() {
			dock.syncPolling()
			fmt.Fprintln(os.Stdout, "hidden")
			native.savePrivacyTexts(true)
			native.retainCardThumbnails()
			native.stopSession()
			preview.clear()
			visibilityChanged.Emit(win, false)
			fmt.Fprintln(os.Stdout, "recording-cancel")
		})
		win.OnMove(func() {
			if platform.NativeWayland() {
				dock.shown = time.Now()
			}
			if native.hover.row.Id != 0 || preview.flyout.EntryID() != 0 {
				native.hover.reset()
				preview.clear()
			}
		})
		win.OnFileDrop(func(e *mygo.FileDropEvent) {
			if fileDragPending.Load() {
				return
			}
			if native.showEmoji && !native.showSettings {
				native.importEmojiPaths(e.Paths)
			} else {
				native.dropFiles(e.Paths)
			}
		})
		win.OnClose(func(event *mygo.CloseEvent) {
			if native.winV.Changing() || native.updater.View().StartingInstall {
				event.PreventDefault()
				shell.hideMain(win)
				return
			}
			diagnostics.record("window-close", 0, nil)
			fmt.Fprintln(os.Stdout, "closing")
		})
		win.OnClosed(func() {
			native.savePrivacyTexts(true)
			native.waitForPrivacyTexts()
			native.stopSession()
			native.updater.Stop()
			shell.lifecycle.CancelResume()
			shell.lifecycle.CancelIdle()
			dock.hidden = false
			dock.closeTab()
			dock.configure(false)
			preview.clear()
			if attach != nil {
				preview.main = nil
				dock.window, dock.show = nil, nil
				shell.keepMainAlive, shell.idleCloseDelay, shell.nativePrepare = nil, nil, nil
				return
			}
			mygo.App.Quit()
		})
		if follow {
			placeWindowAtCursor(win)
		}
		if savedWidth != 0 {
			if scale := mainWindowScale(win); scale > 0 {
				size := platform.ScaledSize(savedWidth, savedHeight, 1/scale)
				win.SetContentSize(size.Width, size.Height)
				if follow {
					placeWindowAtCursor(win)
				} else {
					win.Center()
				}
			}
		}
		history.target.Capture(ctx)
		diagnostics.record("native-content-ready", 0, nil)
		desktopTiming("child native window creation", windowStarted)
		if attach == nil || attach(native) {
			// A cold search must not race a passive history presentation.
			// Initialize the session once, then request its keyboard control.
			shell.requestShow(win, platform.NativeWayland(), false, destination != "")
			if destination == "settings" {
				native.openSettings()
				native.syncNativeView()
			} else if destination == "search" {
				native.requestSearchFocus()
				native.syncNativeView()
			}
		}
		physicalSize := func() desktopruntime.WindowSize {
			width, height := win.ContentSize()
			scale := mainWindowScale(win)
			native.updateCardScale(scale)
			size := platform.ScaledSize(width, height, scale)
			return desktopruntime.WindowSize{Width: size.Width, Height: size.Height}
		}
		lastSize := physicalSize()
		observeSize := func() {
			if native.qrZoom != nil || !win.IsVisible() || win.IsMinimized() || win.IsMaximized() || toplevelFullScreen(win) {
				return
			}
			size := physicalSize()
			if size == lastSize || size.Width < 200 || size.Height < 200 || size.Width > 32768 || size.Height > 32768 {
				return
			}
			lastSize = size
			select {
			case <-sizes:
			default:
			}
			sizes <- size
		}
		win.OnResize(func() { preview.clear(); observeSize() })
		win.OnClose(func(*mygo.CloseEvent) { observeSize() })
		if attach != nil {
			return
		}
		go func() {
			var trayState trayToggleState
			commands := desktopruntime.NewResidentScanner(os.Stdin)
			for commands.Scan() {
				command := commands.Text()
				if len(command) > 0 && command[0] == '{' {
					if acceptRecordingEvent(win, command, native) {
						continue
					}
					reply := shell.resident.accept(command)
					if reply.ActionFailure != 0 {
						mygo.RunOnMain(func() {
							shell.reportActionFailure(native, reply.ActionFailure)
						})
					}
					if reply.ShortcutBindings != nil {
						mygo.RunOnMain(func() {
							if !win.IsDestroyed() {
								native.shortcutBindings = *reply.ShortcutBindings
								native.syncSettingsView()
							}
						})
					}
					if reply.RegionLayer != nil {
						behind := *reply.RegionLayer
						mygo.RunOnMain(func() {
							if !win.IsDestroyed() {
								platform.SetHistoryBehindSelector(win, behind)
							}
						})
					}
					if reply.UpdateStatus != nil || reply.UpdateChannel != "" {
						mygo.RunOnMain(func() {
							if win.IsDestroyed() {
								return
							}
							changed := reply.UpdateStatus != nil && native.updater.ApplyInstallStatus(*reply.UpdateStatus)
							if reply.UpdateChannel != "" && native.applyUpdateCheck(reply) && native.settingsPaneVisible("about") {
								changed = true
							}
							if changed {
								native.syncNativeView()
								win.Invalidate()
							}
						})
					}
					continue
				}
				if command == "tray-toggle" {
					mygo.RunOnMain(func() {
						if win.IsDestroyed() {
							return
						}
						request, hide := trayState.toggle((win.IsVisible() && !win.IsMinimized()) || shell.lifecycle.PendingResume() != 0)
						if hide {
							shell.hideMain(win)
							fmt.Fprintln(os.Stdout, "tray-hide")
						} else {
							fmt.Fprintf(os.Stdout, "tray-show:%d\n", request)
						}
					})
					continue
				}
				if command == "tray-reset" {
					mygo.RunOnMain(trayState.cancel)
					continue
				}
				trayShow := command == "tray-show"
				if value, found := strings.CutPrefix(command, "tray-show:"); found {
					request, err := strconv.ParseUint(value, 10, 64)
					if err != nil {
						continue
					}
					accepted := make(chan bool, 1)
					mygo.RunOnMain(func() { accepted <- trayState.accept(request) })
					if !<-accepted {
						continue
					}
					trayShow = true
				}
				if trayShow {
					command = "show"
				} else if command == "show" || command == "toggle" || command == "settings" || command == "search" || command == "rebuild" {
					mygo.RunOnMain(trayState.cancel)
				}
				if command == "rebuild" {
					diagnostics.record("rebuild-request", 0, nil)
					mygo.RunOnMain(func() { win.Close() })
					continue
				}
				if command == "toggle" && (platform.WindowFocused(win) || shell.passiveReveal && win.IsVisible()) {
					mygo.RunOnMain(func() { shell.hideMain(win) })
					continue
				}
				if command == "show" || command == "toggle" || command == "settings" || command == "search" {
					wakeStarted := time.Now()
					// Accept the wake before any Host read can outlive the old idle
					// deadline. The UI-thread generation also invalidates a queued timer.
					wakeGeneration := shell.lifecycle.AcceptWake(mygo.RunOnMain)
					reposition := !platform.WindowFocused(win)
					if reposition {
						history.target.Capture(ctx)
					}
					desktopTiming("warm native preparation", wakeStarted)
					mygo.RunOnMain(func() {
						if !win.IsDestroyed() && shell.lifecycle.AcceptsWake(wakeGeneration) {
							if command == "settings" {
								native.openSettings()
							}
							// Explorer can still own the foreground after a tray click.
							// Enter keyboard mode only if there is no editor to preserve.
							keyboard := command == "settings" || command == "search" || trayShow && platform.TrayOwnsFocus()
							shell.requestShow(win, reposition, false, keyboard)
							// Wake preparation retires temporary search from the previous presentation.
							if command == "search" {
								native.showSettings, native.showEmoji = false, false
								if native.tagLibrary != nil {
									native.closeTagLibrary()
								}
								native.requestSearchFocus()
								native.syncNativeView()
							}
						}
					})
				}
			}
			shell.resident.requests.Close()
			diagnostics.record("resident-pipe-ended", 0, commands.Err())
			mygo.App.Quit()
		}()
	}
	mygo.App.WhenReady(func() {
		initializeSystemLanguage()
		if attach != nil {
			shell.rebuildMain = buildWindow
			mygo.App.OnWindowAllClosed(func() {})
		}
		buildWindow()
	})
	return mygo.App.Run()
}

func main() {
	// Preview is a separate, offline entry point. In particular do not
	// activate an existing instance or initialize a Darwin/desktop session.
	launch := run
	if len(os.Args) > 1 && os.Args[1] == "--theme-preview" {
		launch = func() error { return runThemePreview(os.Args[2:]) }
	}
	if err := launch(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
