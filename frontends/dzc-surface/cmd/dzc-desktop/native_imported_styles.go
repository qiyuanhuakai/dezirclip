package main

import (
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/desktop"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
	nativerecipes "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes/native"
)

func (s nativeWindowSurface) transparentCanvas() bool {
	// At zero the image is visible as-is. No lens should resample it.
	return s.opacity == 0 || s.bitmap == nil || s.backgroundOpacity < 100
}

// The selected catalog entry determines the renderer, never its base theme.
func (n *nativeMain) desktopOptions() desktop.Options {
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
	return options
}

func (n *nativeMain) desktopStyles() desktop.Styles {
	options := n.desktopOptions()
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

// Keep the trigger at the same coordinates in both states. A Size transition
// on the enclosing card scales all of its existing rows about the center on
// every reflow, even when only a single help line was inserted at the bottom.
// Animate newly mounted content separately, without moving the scroll anchor.
func (n *nativeMain) accordionForm() *patterns.Form {
	appearance := nativerecipes.Form(n.themeBase(), n.mode)
	if custom := n.importedTheme; custom != nil && custom.skin != nil {
		skin, err := custom.skin.Appearance(n.mode)
		if err != nil {
			return n.settingsForm()
		}
		appearance = skin.Form()
	} else if custom != nil {
		// Retain the saved CSS / portable widget paint. An imported theme
		// must not opt the surrounding accordion back into size animation.
		if legacy, ok := n.desktopStyles().(interface {
			Widget(string) theme.WidgetStyle
		}); ok {
			appearance.Frame = legacy.Widget("settingsGroup")
			appearance.ExpandedFrame = legacy.Widget("settingsGroupOpen")
			appearance.Heading = legacy.Widget("settingsGroupHeader")
			appearance.ExpandedHeading = legacy.Widget("settingsGroupHeaderOpen")
			appearance.Chevron = legacy.Widget("settingsGroupChevron")
			appearance.Body = legacy.Widget("settingsGroupContent")
		}
	}
	appearance.TransitionMs = 0
	closed, open := &appearance.Frame, &appearance.ExpandedFrame
	for i, inset := range open.Padding {
		appearance.Body.Padding[i] += max(0, inset-closed.Padding[i])
	}
	open.Padding = closed.Padding
	open.MarginTop = closed.MarginTop
	appearance.ExpandedHeading.Height = appearance.Heading.Height
	appearance.ExpandedHeading.Padding = appearance.Heading.Padding
	options := n.desktopOptions()
	closed.TransparentCanvas = options.TransparentCanvas
	open.TransparentCanvas = options.TransparentCanvas
	return patterns.NewForm(appearance, options.InterfaceFont, options.SurfaceOpacity)
}
