package main

import "github.com/qiyuanhuakai/deziro-ui/packages/ui-native/desktop"

// The selected catalog entry determines the renderer, never its base theme.
func (n *nativeMain) customStyles() desktop.Styles {
	options := desktop.Options{InterfaceFont: nativeInterfaceFont(n.preferences), MonospaceFont: n.mainMonospaceFont()}
	if presentation := n.presentation; presentation != nil {
		options.SurfaceOpacity = func() int { return presentation.surface.Get().opacity }
	} else {
		opacity := n.currentSurfaceOpacity()
		options.Opacity = &opacity
	}
	if kit := n.portableThemeKit(); kit != nil {
		return desktop.FromRecipe(*kit, n.preset().Tokens(), options, func() bool { return n.list.List != nil && n.list.List.FocusVisible() })
	}
	return n.preset().CSSStyles(options)
}
