package main

import (
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/desktop"
	nativerecipes "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes/native"
)

func (s nativeWindowSurface) transparentCanvas() bool {
	// At zero the image is visible as-is. No lens should resample it.
	return s.opacity == 0 || s.bitmap == nil || s.backgroundOpacity < 100
}

// The selected catalog entry determines the renderer, never its base theme.
func (n *nativeMain) desktopStyles() desktop.Styles {
	options := desktop.Options{InterfaceFont: nativeInterfaceFont(n.preferences), MonospaceFont: n.mainMonospaceFont()}
	if presentation := n.presentation; presentation != nil {
		glass := n.desktopGlass()
		options.SurfaceOpacity = func() int {
			s := presentation.surface.Get()
			if glass && s.bitmap == nil {
				return desktopGlassLayers(s.opacity).card
			}
			return s.opacity
		}
		options.TransparentCanvas = func() bool {
			return presentation.surface.Get().transparentCanvas()
		}
	} else {
		opacity := n.currentSurfaceOpacity()
		options.Opacity = &opacity
	}
	focus := func() bool { return n.list.List != nil && n.list.List.FocusVisible() }
	if n.importedTheme == nil {
		return nativerecipes.Desktop(n.themeBase(), n.mode, options, focus)
	}
	if skin := n.importedTheme.skin; skin != nil {
		mode := "light"
		if n.mode == "dark" {
			mode = "dark"
		}
		if scoped, err := desktop.FromSkin(*skin, mode, n.preset().Tokens(), options, focus); err == nil {
			return scoped
		}
	}
	if kit := n.portableThemeKit(); kit != nil {
		return desktop.FromRecipe(*kit, n.preset().Tokens(), options, focus)
	}
	return n.preset().CSSStyles(options)
}
