package main

import "github.com/qiyuanhuakai/deziro-ui/packages/ui-native/csscompat"

// Only saved CSS and the base styles of portable themes need this adapter.
func (n *nativeMain) importedStyles() csscompat.Styles {
	options := csscompat.Options{InterfaceFont: nativeInterfaceFont(n.preferences), MonospaceFont: n.mainMonospaceFont()}
	if presentation := n.presentation; presentation != nil {
		options.SurfaceOpacity = func() int { return presentation.surface.Get().opacity }
	} else {
		opacity := n.currentSurfaceOpacity()
		options.Opacity = &opacity
	}
	return n.preset().CSSStyles(options)
}
