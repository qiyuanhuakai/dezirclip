package main

import (
	"context"
	"os/exec"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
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

func nativeWaylandRequested() bool                                 { return false }
func dockingAvailable() bool                                       { return false }
func showDockedMain(w *mygo.Window, bounds mygo.Rectangle, _ bool) { w.SetBounds(bounds); w.Show() }
func readDockPointer() (mygo.Point, bool, bool) {
	return mygo.Screen.CursorScreenPoint(), platform.PrimaryPointerDown(), true
}
func readDockSample(*mygo.Window) (dockSample, bool) { return dockSample{}, false }
func configureSoftwareWebview(*exec.Cmd)             {}
func (*DesktopShell) PlatformInfo() platformInfo     { return platformInfo{Platform: "darwin"} }
func (*DesktopShell) SystemThemeMode(context.Context) string {
	if mygo.Theme.IsDark() {
		return "dark"
	}
	return "light"
}
func trayHostAvailable(t *mygo.Tray) bool { return t != nil }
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

func applyWindowAppearance(w *mygo.Window, _, _ string, _ bool) error {
	return w.SetBackgroundColor("#00000000")
}

func updateWindowAppearance(*mygo.Window, string, string, string, bool) error { return nil }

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
