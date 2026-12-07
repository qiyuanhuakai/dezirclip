package main

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func drawDockTab(horizontal bool, reveal func()) {
	transparent := ui.LightTheme()
	transparent.Background = style.Transparent
	ui.Current().SetTheme(transparent)
	hit := ui.ButtonBase().Label("Show DezirClip").FocusRing(false).KeepFocus().
		Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center),
			style.Background(style.Transparent), style.Cursor(style.CursorPointer)).
		OnClick(reveal).OnHover(func(over bool) {
		if over {
			reveal()
		}
	})
	size := hit.Size()
	hit.Children(func() {
		marker := ui.Box().Style(style.Radius(3), style.Background(style.RGB(36, 94, 181).Alpha(200.0/255))).PassThrough(true)
		if horizontal {
			marker.Style(style.Width(func() float32 { return max(1, size.Get().Width-24) }), style.Height(5))
		} else {
			marker.Style(style.Width(5), style.Height(func() float32 { return max(1, size.Get().Height-24) }))
		}
	})
}
