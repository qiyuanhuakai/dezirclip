package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/windowappearance"
)

func mainWindowScale(w *mygo.Window) float64 {
	return mygo.Screen.DisplayMatching(w.Bounds()).ScaleFactor
}

func restoreMainPosition(w *mygo.Window, docked bool) {
	if !dockingAvailable() {
		return
	}
	bounds := w.Bounds()
	point := platform.VisiblePosition(bounds, mygo.Screen.DisplayMatching(bounds).WorkArea, docked)
	if point.X != bounds.X || point.Y != bounds.Y {
		w.SetPosition(point.X, point.Y)
	}
}

func nativeWaylandRequested() bool {
	return platform.NativeWayland()
}

func dockingAvailable() bool {
	services, ok := os.LookupEnv("DEZIRCLIP_DISABLE_LINUX_SERVICES")
	if !ok {
		services = os.Getenv("TIEZ_DISABLE_LINUX_SERVICES")
	}
	for _, service := range strings.FieldsFunc(services, func(r rune) bool { return r == ',' || r == ';' || r == ' ' }) {
		if strings.EqualFold(service, "edge_docking") || strings.EqualFold(service, "all") {
			return false
		}
	}
	return !nativeWaylandRequested() || platform.SupportsLayerOutput()
}

func showDockedMain(w *mygo.Window, bounds mygo.Rectangle, _ bool) {
	display := mygo.Screen.DisplayMatching(bounds)
	point := mygo.Point{X: bounds.X, Y: bounds.Y}
	if nativeWaylandRequested() {
		point = platform.VisiblePosition(bounds, display.WorkArea, true)
		w.SetPosition(point.X, point.Y)
		w.Show()
		return
	}
	screen := display.Bounds
	if max(bounds.X, screen.X) >= min(bounds.X+bounds.Width, screen.X+screen.Width) ||
		max(bounds.Y, screen.Y) >= min(bounds.Y+bounds.Height, screen.Y+screen.Height) {
		point = platform.VisiblePosition(bounds, display.WorkArea, true)
	}
	platform.MoveX11Window(w, point)
	w.Show()
	platform.MoveX11Window(w, point)
}

func readDockPointer() (mygo.Point, bool, bool) {
	point, mask, ok := platform.RootPointer()
	return point, mask&(7<<8) != 0, ok
}

func readDockSample(w *mygo.Window) (dockSample, bool) {
	if nativeWaylandRequested() {
		if !platform.IsLayerShell(w) {
			return dockSample{}, false
		}
		bounds := w.Bounds()
		inside, pressed := platform.WaylandPointerState(w)
		return dockSample{
			window: bounds, monitor: mygo.Screen.DisplayMatching(bounds).Bounds, inside: inside, pressed: pressed,
		}, true
	}
	p, pressed, ok := readDockPointer()
	if !ok || pressed {
		return dockSample{}, false
	}
	bounds := w.Bounds()
	return dockSample{window: bounds, monitor: mygo.Screen.DisplayMatching(bounds).Bounds, cursor: p}, true
}

func configureSoftwareWebview(child *exec.Cmd) {
	child.Env = append(os.Environ(), "WEBKIT_DISABLE_COMPOSITING_MODE=1", "WEBKIT_DISABLE_DMABUF_RENDERER=1")
}

func placeWindowAtCursor(w *mygo.Window) {
	if nativeWaylandRequested() {
		return
	}
	cursor := mygo.Screen.CursorScreenPoint()
	area := mygo.Screen.DisplayNearestPoint(cursor).WorkArea
	width, height := w.Size()
	if area.Width <= 0 || area.Height <= 0 || width <= 0 || height <= 0 {
		return
	}
	point := platform.NearCursor(cursor, area, width, height)
	w.SetPosition(point.X, point.Y)
}

func (*DesktopShell) PlatformInfo() platformInfo {
	return platformInfo{Platform: "linux", Linux: true, Wayland: platform.NativeWayland()}
}

// Creating an AppIndicator exports an item even on desktops without a tray host.
func trayHostAvailable(_ *mygo.Tray) bool {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "gdbus", "call", "--session",
		"--dest", "org.kde.StatusNotifierWatcher", "--object-path", "/StatusNotifierWatcher",
		"--method", "org.freedesktop.DBus.Properties.Get",
		"org.kde.StatusNotifierWatcher", "IsStatusNotifierHostRegistered").Output()
	return err == nil && strings.TrimSpace(string(out)) == "(<true>,)"
}

func (*DesktopShell) SystemThemeMode(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	for _, key := range []string{"color-scheme", "gtk-theme"} {
		out, err := exec.CommandContext(ctx, "gsettings", "get", "org.gnome.desktop.interface", key).Output()
		if err == nil {
			value := strings.ToLower(string(out))
			if strings.Contains(value, "dark") {
				return "dark"
			}
			if key == "color-scheme" && strings.Contains(value, "light") {
				return "light"
			}
		}
	}
	return "system"
}

func applyWindowAppearance(w *mygo.Window, _ windowappearance.Frame, _ string, _ bool) error {
	return w.SetBackgroundColor("#00000000")
}

func updateWindowAppearance(*mygo.Window, windowappearance.Frame, windowappearance.Frame, string, bool) error {
	return nil
}

func applyWindowBorder(*mygo.Window, string, bool) error { return nil }

func previewDisplay(_ *mygo.Window, bounds mygo.Rectangle) (mygo.Rectangle, mygo.Point) {
	return mygo.Screen.DisplayMatching(bounds).WorkArea, mygo.Screen.CursorScreenPoint()
}

func previewPointerInside(w *mygo.Window) bool {
	if platform.NativeWayland() {
		return platform.PointerOnWaylandSurface(w)
	}
	bounds, pointer := w.Bounds(), mygo.Screen.CursorScreenPoint()
	return pointer.X >= bounds.X && pointer.X < bounds.X+bounds.Width &&
		pointer.Y >= bounds.Y && pointer.Y < bounds.Y+bounds.Height
}
