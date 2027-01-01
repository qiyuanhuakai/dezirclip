package main

import (
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/desktop"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
	nativerecipes "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes/native"
)

// Drop-downs cover other controls. Use the recipe's solid menu surface, not
// the window tint or the independently adjustable context-menu opacity.
// Only the popup changes; the field, toolbar and selection keep their skin.
type nativeDropdownTheme struct {
	appearance desktop.Appearance
	kit        controls.Kit
	host       desktop.Options
}

func (n *nativeMain) glassDropdowns() (nativeDropdownTheme, bool) {
	if !n.glassContextMenu() {
		return nativeDropdownTheme{}, false
	}
	return n.dropdownTheme()
}

func (n *nativeMain) dropdownTheme() (nativeDropdownTheme, bool) {
	kit, ok := n.builtinRecipeKit()
	if !ok {
		return nativeDropdownTheme{}, false
	}
	var skin desktop.Skin
	if n.importedTheme != nil {
		if n.importedTheme.skin == nil {
			return nativeDropdownTheme{}, false
		}
		skin = *n.importedTheme.skin
	} else if skin, ok = nativerecipes.Skin(n.themeBase()); !ok {
		return nativeDropdownTheme{}, false
	}
	mode := "light"
	if n.mode == "dark" {
		mode = "dark"
	}
	appearance, err := skin.Appearance(mode)
	if err != nil {
		return nativeDropdownTheme{}, false
	}
	host := n.desktopOptions()
	if host.SurfaceOpacity == nil && host.Opacity != nil {
		opacity := *host.Opacity
		host.SurfaceOpacity = func() int { return opacity }
	}
	kit = kit.WithOpaqueOverlays().WithInterfaceFont(host.InterfaceFont).WithMonospaceFont(host.MonospaceFont)
	return nativeDropdownTheme{appearance, kit, host}, true
}

func (n *nativeMain) dropdownInputs() *patterns.Inputs {
	if d, ok := n.glassDropdowns(); ok {
		return patterns.NewInputs(d.appearance.Inputs(), d.host.InterfaceFont, d.host.SurfaceOpacity).WithRecipe(&d.kit)
	}
	return n.desktopStyles().Inputs()
}

// SearchSelect draws the selected name 9 DIP from the edge, but uses the
// focused editor's own padding for its query. Align the two in every state,
// preserving the indicator space and the recipe's opaque popup.
func (n *nativeMain) themePickerInputs() *patterns.Inputs {
	d, ok := n.dropdownTheme()
	if !ok {
		return n.mainInputs()
	}
	look := d.appearance.Inputs()
	for _, field := range []*theme.WidgetStyle{&look.Select, &look.Focus, &look.Hover, &look.Disabled} {
		field.Padding[3] = 9
		field.Padding[1] = max(20, look.Indicator.Width) + 4
	}
	return patterns.NewInputs(look, d.host.InterfaceFont, d.host.SurfaceOpacity).WithRecipe(&d.kit)
}

func (n *nativeMain) mainToolbar() *patterns.Toolbar {
	if d, ok := n.glassDropdowns(); ok {
		look := d.appearance.Toolbar()
		look.Frame.TransparentCanvas = d.host.TransparentCanvas
		look.Menu.Root.Panel = d.kit.DesktopOverlay("menu", look.Menu.Root.Panel, true)
		look.Menu.Submenu.Panel = d.kit.DesktopOverlay("menu", look.Menu.Submenu.Panel, true)
		return patterns.NewToolbar(look, d.host.InterfaceFont, d.host.SurfaceOpacity)
	}
	return n.desktopStyles().Toolbar()
}

func (n *nativeMain) tagSuggestionRenderer() tagSuggestionRenderer {
	d, ok := n.glassDropdowns()
	if !ok {
		return n.desktopStyles().TagSuggestions
	}
	return func(c *ui.Context, anchor ui.Element, open *ui.Signal[bool], options controls.SearchSuggestionsOptions) {
		controls.StyledTagSuggestions(c, anchor, open, options, controls.TagSuggestionsStyle{
			Appearance: func() theme.TagSuggestionsAppearance {
				look := d.appearance.TagSuggestions()
				look.Panel = d.kit.DesktopOverlay("menu", look.Panel, true)
				return look
			},
			InterfaceFont: d.host.InterfaceFont, SurfaceOpacity: d.host.SurfaceOpacity,
		})
	}
}
