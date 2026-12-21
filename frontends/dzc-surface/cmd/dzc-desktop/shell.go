package main

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/buildinfo"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	desktopruntime "github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/runtime"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/windowappearance"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
)

type DesktopShell struct {
	diagnostics           *desktopDiagnostics
	lifecycle             desktopruntime.WindowLifecycle
	resumeStarted         time.Time // UI-thread timing only.
	pointerPositioning    uint64    // The pending probe belongs to this reveal request.
	refreshMemory         func()
	nativePrepare         func(uint64)
	nativeSettingsChanged func(map[string]string)
	pendingActionFailure  desktopActionFailure
	sharePicker           func(*mygo.Window, string, []string) error
	passivePointer        bool
	passiveReveal         bool
	focusOnResume         bool
	keepMainAlive         func() bool
	rebuildMain           func()
	idleCloseDelay        func() (time.Duration, bool)
	dock                  edgeDock
	resident              residentBridge
	settingsPending       atomic.Bool
	searchPending         atomic.Bool
}

var settingsRequested = mygo.NewEvent[bool]("settings-requested")
var searchRequested = mygo.NewEvent[bool]("search-requested")

func (s *DesktopShell) SyncAppearance(ctx context.Context, appearance theme.Appearance) error {
	if !appearance.Valid() {
		return errors.New("InvalidNativeAppearance")
	}
	return s.resident.send(ctx, residentRequest{Operation: "appearance", Appearance: &appearance}, 5*time.Second)
}

func (shell *DesktopShell) SetIgnoreBlur(ignore bool) {
	shell.dock.ignoreBlur.Store(ignore)
}

func (shell *DesktopShell) TakeSearchRequest() bool { return shell.searchPending.Swap(false) }

func (shell *DesktopShell) TakeSettingsRequest() bool {
	return shell.settingsPending.Swap(false)
}

type platformInfo struct {
	Platform  string `json:"platform"`
	Windows10 bool   `json:"is_windows_10"`
	Windows11 bool   `json:"is_windows_11"`
	Linux     bool   `json:"is_linux"`
	Wayland   bool   `json:"native_wayland"`
}

func (shell *DesktopShell) ApplyAppearance(ctx context.Context, theme, mode string, border, mediaDark bool) error {
	w := mygo.CallerWindow(ctx)
	if w == nil {
		return errors.New("WindowUnavailable")
	}
	if mode == "system" {
		mode = shell.SystemThemeMode(ctx)
		if mode == "system" && mediaDark {
			mode = "dark"
		}
	}
	return applyWindowAppearance(w, windowappearance.Builtin(theme, mode), mode, border)
}

var focusChanged = mygo.NewEvent[bool]("window-focus")
var visibilityChanged = mygo.NewEvent[bool]("window-visibility")
var filesDropped = mygo.NewEvent[[]string]("window-file-drop")

func (*DesktopShell) IsVisible(ctx context.Context) bool {
	w := mygo.CallerWindow(ctx)
	return w != nil && w.IsVisible()
}

func (*DesktopShell) IsFocused(ctx context.Context) bool {
	w := mygo.CallerWindow(ctx)
	return w != nil && w.IsFocused()
}

func (*DesktopShell) Focus(ctx context.Context) error {
	w := mygo.CallerWindow(ctx)
	if w == nil || !w.IsVisible() {
		return errors.New("WindowUnavailable")
	}
	// Re-focusing an already active native window can move WebView keyboard focus
	// away from the recorder that requested activation.
	if !w.IsFocused() {
		w.Focus()
	}
	return nil
}

func (*DesktopShell) BuildInfo() any { return buildinfo.DesktopReport() }

func (l *Library) ProfileInfo(ctx context.Context) (protocol.DesktopProfileInfo, error) {
	return application.ProfileInfo(ctx, l.owner)
}

func (l *Library) OpenDataFolder(ctx context.Context) error {
	return application.OpenDataFolder(ctx, l.owner, mygo.Shell.OpenPath)
}

func (*DesktopShell) FileSize(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, errors.New("FileUnavailable")
	}
	return info.Size(), nil
}

func (*DesktopShell) Version() string { return buildinfo.Version }

func (*DesktopShell) SetAlwaysOnTop(ctx context.Context, pinned bool) error {
	w := mygo.CallerWindow(ctx)
	if w == nil {
		return errors.New("WindowUnavailable")
	}
	w.SetAlwaysOnTop(pinned)
	return nil
}

func (*DesktopShell) OpenURL(raw string) error {
	link, err := url.Parse(raw)
	if err != nil || link.Scheme != "https" || link.Host != "github.com" || link.User != nil ||
		(link.Path != "/qiyuanhuakai/dezirclip" && !strings.HasPrefix(link.Path, "/qiyuanhuakai/dezirclip/")) {
		return errors.New("unsupported application link")
	}
	return mygo.Shell.OpenExternal(raw)
}

type fileDialog struct {
	Title       string         `json:"title"`
	DefaultPath string         `json:"defaultPath"`
	Directory   bool           `json:"directory"`
	Multiple    bool           `json:"multiple"`
	Filters     []dialogFilter `json:"filters"`
}

type dialogFilter struct {
	Name       string   `json:"name"`
	Extensions []string `json:"extensions"`
}

func (d fileDialog) nativeFilters() []mygo.FileFilter {
	filters := make([]mygo.FileFilter, len(d.Filters))
	for i, filter := range d.Filters {
		filters[i] = mygo.FileFilter{Name: filter.Name, Extensions: filter.Extensions}
	}
	return filters
}

func (s *DesktopShell) beginNativeDialog(window *mygo.Window) func() {
	s.dock.dialogs.Add(1)
	mygo.RunOnMain(func() {
		// X11 transfers focus to the transient, then back to its parent.
		// Keep the parent eligible throughout an explicit modal interaction.
		if s.passivePointer && !s.passiveReveal && window.IsVisible() && !window.IsFocused() {
			window.Focus()
		}
		platform.SetHistoryBehindDialog(window, true)
	})
	return func() {
		mygo.RunOnMain(func() { platform.SetHistoryBehindDialog(window, false) })
		s.dock.dialogs.Add(-1)
	}
}

func (s *DesktopShell) Open(ctx context.Context, options fileDialog) ([]string, error) {
	window := mygo.CallerWindow(ctx)
	endDialog := s.beginNativeDialog(window)
	defer endDialog()
	return mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Title: options.Title,
		DefaultPath: options.DefaultPath, Directory: options.Directory, Multiple: options.Multiple, Filters: options.nativeFilters()})
}

func (s *DesktopShell) Save(ctx context.Context, options fileDialog) (string, error) {
	window := mygo.CallerWindow(ctx)
	endDialog := s.beginNativeDialog(window)
	defer endDialog()
	return mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: window, Title: options.Title,
		DefaultPath: options.DefaultPath, Filters: options.nativeFilters()})
}

func (s *DesktopShell) Message(ctx context.Context, text, title string, kind mygo.MessageType, labels []string, cancel int) (int, error) {
	window := mygo.CallerWindow(ctx)
	endDialog := s.beginNativeDialog(window)
	defer endDialog()
	result, err := mygo.Dialog.Message(mygo.MessageOptions{Parent: window, Title: title, Message: text,
		Type: kind, Buttons: labels, CancelButton: cancel})
	return result.Button, err
}
