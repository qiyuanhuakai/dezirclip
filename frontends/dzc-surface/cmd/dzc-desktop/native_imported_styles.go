package main

import (
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

// importedKit adapts saved CSS and the base styles of portable themes.
// Built-in themes use typed recipes directly.
func (n *nativeMain) importedKit() uikit.Kit {
	kit := n.preset().Kit().WithInterfaceFont(nativeInterfaceFont(n.preferences)).
		WithMonospaceFont(n.mainMonospaceFont())
	if presentation := n.presentation; presentation != nil {
		return kit.WithSurfaceOpacityReader(func() int { return presentation.surface.Get().opacity })
	}
	return kit.WithSurfaceOpacity(n.currentSurfaceOpacity())
}

func compatibilityTagSuggestions(kit uikit.Kit) tagSuggestionRenderer {
	return func(c *ui.Context, input ui.Element, open *ui.Signal[bool], options controls.SearchSuggestionsOptions) {
		kit.TagSuggestions(c, input, open, uikit.TagSuggestionsOptions(options))
	}
}
