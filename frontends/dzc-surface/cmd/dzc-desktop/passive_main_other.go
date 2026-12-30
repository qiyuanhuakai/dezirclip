//go:build !windows

package main

import (
	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

func shouldHideOnMainToggle(w *mygo.Window, passive bool) bool {
	return platform.WindowFocused(w) || passive && w.IsVisible()
}

func showPassiveMain(w *mygo.Window) { w.ShowInactive() }
