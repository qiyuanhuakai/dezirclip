package main

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
	nativerecipes "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes/native"
)

func (g *gallery) parityFixture(c *ui.Context, kit uikit.Kit, name string) bool {
	switch name {
	case "cli-settings":
		g.cliSettingsFixture(c, kit)
	case "capture-actions":
		g.captureActionsFixture(c)
	case "capture-engine":
		g.captureEngineFixture(c)
	case "fixed-capture-renderer":
		ui.Column().Style(s.Width(330)).Children(func() {
			g.form.Row(c, patterns.FormRowOptions{Detail: true}).Children(func() {
				g.form.DetailLabel(c, "Quick Paste interface")
				ui.Text("MyGo Native").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Wrap(true))
			})
		})
	case "theme-manager":
		g.themeManagerFixture(c)
	case "background-settings":
		g.backgroundSettingsFixture(c, kit)
	case "settings-field":
		ui.Column().Style(s.Width(330), s.Gap(8)).Children(func() {
			g.form.Row(c, patterns.FormRowOptions{Stacked: true}).Children(func() {
				g.form.FieldLabel(c, "Interface font", "Setting help: Interface font", "Use the theme font by default.")
				font := ui.NewSignal("example")
				kit.SearchSelect(c, uikit.SearchSelectOptions{Label: "Interface font", Value: font, Choices: []uikit.SelectOption{
					{Label: "Default font"}, {Value: "example", Label: "Example Sans"},
				}})
			})
			g.form.Row(c, patterns.FormRowOptions{}).Children(func() {
				g.form.InlineLabel(c, "Idle timeout", "", "")
				timeout := ui.NewSignal("30")
				controls.CommitNumberField(c, timeout, controls.NumberFieldOptions{Label: "Idle timeout", Appearance: nativerecipes.NumberField(g.theme, g.mode)}, nil, nil).Style(s.Width(112))
			})
		})
	case "settings-section-card":
		if g.state == "wide" {
			g.form.Section(c, "General settings", nil, func() int { return 2 }, func() {
				g.form.Label(c, "Start hidden")
				g.form.Label(c, "Open near pointer")
				path := ui.NewSignal("C:/Example/Clipboard")
				ui.Column().Style(s.ColumnSpan(-1)).Children(func() { kit.TextField(c, path, "Data path") })
			})
			break
		}
		if strings.HasPrefix(g.state, "stack") {
			patterns.FormStack(c, func() {
				g.form.Section(c, "General settings", g.groupOpen, nil, func() {
					g.form.Label(c, "Keep clipboard history")
				})
				g.form.Section(c, "Clipboard settings", ui.NewSignal(false), nil, func() {})
				g.form.Section(c, "Privacy settings", ui.NewSignal(false), nil, func() {})
			})
			break
		}
		g.form.Section(c, "General settings", g.groupOpen, nil, func() {
			g.form.Label(c, "Keep clipboard history")
		})
	case "settings-choices":
		width := float32(330)
		system, stable, preview := "System", "Stable", "Preview"
		if g.state == "narrow" {
			width = 168
			system, stable, preview = "Follow system appearance", "Stable releases", "Preview releases"
		}
		disabled := func() bool { return g.state == "disabled" }
		ui.Column().Style(s.Width(width), s.Gap(8)).Children(func() {
			g.form.Label(c, "Color mode")
			g.form.Choices(c, "Color mode", g.colorChoice.Get, []controls.RadioOption{
				{Value: "system", Label: system}, {Value: "light", Label: "Light"}, {Value: "dark", Label: "Dark"},
			}, false, disabled, g.colorChoice.Set)
			g.form.Label(c, "Update channel")
			g.form.Choices(c, "Update channel", g.channelChoice.Get, []controls.RadioOption{
				{Value: "stable", Label: stable}, {Value: "preview", Label: preview},
			}, true, disabled, g.channelChoice.Set)
		})
	case "hotkey-list":
		keys := g.form.Shortcuts("linux")
		if g.state == "win-v" {
			keys = g.form.Shortcuts("windows")
		}
		bindings := ui.NewSignalFunc(g.bindings, slices.Equal)
		keys.ListEditor(c, "Global hotkey", func() {
			keys.Binding(c, patterns.ShortcutBindingOptions{Label: "+ Global hotkey", Placeholder: "+ Global hotkey"})
		}, func() {
			keys.List(c, patterns.ShortcutListOptions{
				ReadValues: bindings.Get, Placeholder: "Not set", RemoveLabel: "Delete",
				CanRemove: func(value string) bool { return len(bindings.Get()) > 1 && (g.state != "win-v" || value != "Super+V") },
				OnRemove: func(value string) {
					next := slices.DeleteFunc(slices.Clone(bindings.Peek()), func(binding string) bool { return value == binding })
					bindings.Set(next)
				},
			})
		})
	case "emoji-favorites":
		windowSize := c.Size()
		padding := g.fixturePadding()
		options := uikit.EmojiFavoritesOptions{
			ContentWidth: func() float32 { return windowSize.Get().Width - padding[1] - padding[3] },
			Count:        func() int { return 1 },
			Label:        "Favorites", AddLabel: "Add emoji", Hint: "Drag to add emoji", DropLabel: "Drop images here",
			Dragging: func() bool { return g.state == "drop" }, Item: func(c *ui.Context, _ int, width float32) {
				kit.EmojiFavoriteTile(c, uikit.EmojiFavoriteOptions{
					Name: "Example image", RemoveLabel: "Delete favorite", Width: width,
					OnRemove: func() {},
					Preview:  func() { ui.Text("🌿").PassThrough(true) },
				})
			}}
		if g.state == "empty" || g.state == "drop" {
			options.Count, options.EmptyTitle, options.EmptyHint = func() int { return 0 }, "No emoji yet", "Click or drag images to add quickly"
		}
		ui.Column().Style(s.Width(s.Fill), s.Height(220)).Children(func() {
			kit.EmojiFavorites(c, &g.characterList, options)
		})
	case "settings-data":
		ui.Column().Style(s.Width(330), s.Gap(8)).Children(func() {
			g.form.Readout(c, "Data storage path", func() string { return "C:/Example/Documents/Clipboard/profile.db" }, func() {
				g.form.Action(c, "Change", nil, false)
				g.form.Action(c, "Open", nil, false)
			})
			g.form.Actions(c, func() {
				g.form.Action(c, "Export data", controls.Glyph("Download"), false)
				g.form.Action(c, "Import data", controls.Glyph("Upload"), false)
			})
		})
	case "history-typography":
		g.historyTypographyFixture(c, kit)
	case "history-preview-status":
		g.historyPreviewStatusFixture(c, kit)
	case "history-rich-text":
		html := `<p><strong>Release checklist</strong> <em>from the editor</em></p>
<p><u>Review notes</u> and <a href="#details">open the draft.</a></p>
<p>Check the Windows and Linux packages.</p>
<p>Ask for feedback after the preview.</p>
<p>Keep the original file with the notes.</p>`
		if strings.HasPrefix(g.state, "code") {
			html = "<pre>Release checklist\n\nverify preview packages</pre>"
		}
		if g.state == "code-inline" {
			html = `<p><strong>Release checklist</strong> <code>pnpm run build</code></p>`
		}
		if g.state == "code-custom" {
			kit = kit.WithInterfaceFont("Georgia").WithMonospaceFont("Courier New")
		}
		kit.HistoryCard(c, uikit.HistoryCardOptions{
			Source: "Editor", Time: "12:30", Summary: "Formatted clipboard card",
			Actions: []uikit.HeaderAction{{Icon: "pin", Label: "Pin"}, {Icon: "tag", Label: "Tags"}, {Icon: "hide", Label: "Delete"}},
			Compact: g.state == "compact" || g.state == "code-compact",
			Rich:    uikit.ParseHistoryRichText(html),
		})
	case "backup-dialog":
		g.backupDialogFixture(c, kit)
	case "settings-update":
		ui.Column().Style(s.Width(330), s.Gap(8)).Children(func() {
			g.form.ValuePair(c, "Installed version", "v0.2.0-beta.4")
			g.form.ValuePair(c, "Channel version", "v0.2.0-beta.5")
			options := patterns.ProgressOptions{Symbol: controls.Glyph("ShieldCheck"), Label: "Update download progress", Status: "Downloading update…", Amount: "42%", Fraction: 0.42}
			switch g.state {
			case "installing":
				options.Status, options.Amount, options.Fraction = "Installing and restarting…", "100%", 1
				options.Note = "Official update signature verified"
			case "unknown-size":
				options.Amount, options.Fraction = "2.5 MiB", -1
			}
			g.form.Progress(c, options)
		})
	case "settings-update-actions":
		ui.Column().Style(s.Width(330), s.Gap(8)).Children(func() {
			busy := g.state == "busy"
			g.form.Commands(c, func() {
				g.form.Command(c, controls.Glyph("RefreshCw"), "Check now", busy)
				g.form.Command(c, controls.Glyph("Download"), "Install update", busy)
				g.form.Command(c, controls.Glyph("ExternalLink"), "Open release page", false)
			})
			if busy {
				g.form.Progress(c, patterns.ProgressOptions{Symbol: controls.Glyph("ShieldCheck"),
					Label: "Update download progress", Status: "Downloading update…", Amount: "42%", Fraction: 0.42,
				})
			}
		})
	case "font-select":
		ui.Column().Style(s.Width(350), s.Gap(6), s.Padding(6, 0)).Children(func() {
			g.form.Label(c, "Interface font")
			value := ui.NewSignal("Georgia")
			georgia := uikit.SelectOption{Value: "Georgia", Label: "Georgia", FontFamily: "Georgia, serif"}
			courier := uikit.SelectOption{Value: "Courier New", Label: "Courier New", FontFamily: "Courier New, monospace"}
			options := []uikit.SelectOption{{Label: "Default font"}}
			if g.state == "keyboard-long" {
				options = append(options, courier)
				for i := range 30 {
					label := fmt.Sprintf("Example family %02d", i)
					options = append(options, uikit.SelectOption{Value: label, Label: label})
				}
				options = append(options, georgia)
			} else {
				options = append(options, georgia, courier)
			}
			kit.SearchSelect(c, uikit.SearchSelectOptions{Label: "Interface font", Value: value,
				Choices: options})
		})
	case "preview-text":
		appearance := *c.Theme()
		appearance.FontSize = 11
		if g.state == "large" {
			appearance.FontSize = 18
		}
		c.SetTheme(&appearance)
		ui.Column().Style(s.Width(365), s.Height(90)).Children(func() {
			uikit.PreviewText(c, "Read the clipboard preview.\nThe second line stays visible.")
		})
	case "search-select":
		scope := ui.Column().Style(s.Width(385), s.Gap(12))
		label := "Images"
		var choices []uikit.SelectOption
		if g.state == "app-inherited" || g.state == "app-same-name" {
			label = "Code"
			choices = []uikit.SelectOption{{Label: "Follow text setting (Example Editor)"},
				{Value: "C:/Apps/CodeEditor.exe", Label: "Code Editor (C:/Apps/CodeEditor.exe)"},
				{Value: "D:/Portable/CodeEditor.exe", Label: "Code Editor (D:/Portable/CodeEditor.exe)"}}
		} else {
			choices = []uikit.SelectOption{{Label: "System default (Example Browser)"}}
			if g.state == "long-options" {
				scope.Style(s.Width(260), s.Margin(0, 0, 0, 150))
				choices = append(choices, uikit.SelectOption{Value: "/example/long", Label: longApplicationLabel})
			}
			choices = append(choices, uikit.SelectOption{Value: "/example/photo-viewer", Label: "Photo Viewer"},
				uikit.SelectOption{Value: "/example/archive", Label: "Archive Manager"})
			if g.state == "accented-app" {
				choices = append(choices, uikit.SelectOption{Value: "/example/Café/Éditeur", Label: "Café Éditeur"})
			}
		}
		scope.Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.Padding(6, 0)).Children(func() {
				g.form.Label(c, "Interface font")
				font := ui.NewSignal("Example Sans")
				kit.SearchSelect(c, uikit.SearchSelectOptions{Label: "Interface font", NoMatches: "No matching fonts", Value: font,
					Choices: []uikit.SelectOption{{Label: "Default font"}, {Value: "Example Sans", Label: "Example Sans"}, {Value: "Example Serif", Label: "Example Serif"}}})
			})
			ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.Padding(6, 0)).Children(func() {
				g.form.Label(c, strings.ToUpper(label)).Style(s.FontSize(11), s.Opacity(0.8))
				kit.SearchSelect(c, uikit.SearchSelectOptions{Label: label, NoMatches: "No matching applications", Value: g.choice,
					Choices: choices})
			})
		})
	case "tag-search":
		ui.Column().Style(s.Width(380), s.Gap(8)).Children(func() {
			rail, picker, contents := ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal("Release notes")
			g.toolbar.Navigation(c, func() {
				g.toolbar.NavigationPicker(c, patterns.NavigationPickerOptions{Icon: controls.Glyph("Tag"), Label: "Tags", SearchLabel: "Find tags", Selected: func() string { return "work" },
					Choices: []patterns.PickerChoice{{ID: "work", PickerItem: patterns.PickerItem{Label: "Work", Detail: "4"}}}})
			}, nil, nil)
			ui.Column().Style(s.Width(156)).Children(func() {
				g.toolbar.NavigationSearch(c, patterns.NavigationSearchOptions{Placement: patterns.RailSearch, Query: rail, Label: "Find a tag"})
			})
			g.toolbar.NavigationSearch(c, patterns.NavigationSearchOptions{Placement: patterns.PopupSearch, Query: picker, Label: "Find tags"})
			g.toolbar.NavigationSearch(c, patterns.NavigationSearchOptions{Placement: patterns.ContentSearch, Query: contents,
				Label: "Search tagged entries", ClearLabel: "Clear search"})
		})
	case "tag-toolbar":
		g.toolbar.Navigation(c, func() {
			g.toolbar.NavigationTitle(c, controls.Glyph("Tag"), "Work")
		}, []patterns.ToolbarAction{
			{Icon: controls.Glyph("ListCollapse"), Label: "Compact view"}, {Icon: controls.Glyph("EyeOff"), Label: "Hide entries", Active: true},
			{Icon: controls.Glyph("ListChecks"), Label: "Manage"}, {Icon: controls.Glyph("Plus"), Label: "Add entry"}, {Icon: controls.Glyph("Ellipsis"), Label: "Tag actions"},
		}, nil)
	case "tag-history-entry":
		width := float32(360)
		if g.state == "compact" {
			width = 245
		}
		area := ui.Column().Style(s.Width(width))
		area.Children(func() {
			for i, name := range []string{"Project notes", "Release checklist"} {
				options := uikit.HistoryCardOptions{Source: "Editor", Time: "12:30", Summary: name,
					Width: width, Compact: g.state == "compact",
					Actions: []uikit.HeaderAction{{Icon: "pin", Label: "Pin"}, {Icon: "tag", Label: "Tags"}, {Icon: "hide", Label: "Delete"}}}
				var selection *uikit.TagHistorySelection
				if g.state != "browse" {
					selected := ui.NewSignal(i != 0)
					selection = &uikit.TagHistorySelection{Label: "Select entry: " + name, Checked: selected.Get,
						OnToggle: func() { selected.Set(!selected.Peek()) }}
				}
				kit.TagHistoryEntry(c, options, selection)
			}
		})
	case "tag-batch-toolbar":
		width := float32(360)
		if g.state == "narrow" {
			width = 205
		}
		area := ui.Column().Style(s.Width(width))
		selected := ui.NewSignal(g.state != "default")
		area.Children(func() {
			ui.DynamicOn(selected.Get, func(allSelected bool) {
				label, count := "Select all", "0 selected"
				if allSelected {
					label, count = "Clear selection", "32 selected"
					if g.state == "narrow" {
						label = "Clear all matching entries"
					}
				}
				g.toolbar.SelectionToolbar(c, controls.BatchToolbarOptions{
					SelectLabel: label, CountLabel: func() string { return count }, ActionLabel: "Delete",
					AllSelected: func() bool { return allSelected }, ActionDisabled: func() bool { return !allSelected }, OnSelect: func() { selected.Set(!allSelected) },
				})
			})
		})
	case "privacy-rules":
		exclusionsFirst := g.state == "resized" || g.state == "focus-exclusions"
		ui.Column().Style(s.Width(490)).Children(func() {
			drawExclusions := func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.Padding(8, 0)).Children(func() {
					g.form.Label(c, "Application exclusions")
					value := ui.NewSignal("Example Editor\nExample Browser")
					g.form.ResizableTextArea(c, value, controls.FieldOptions{Label: "Excluded applications"}, patterns.FullWidthTextArea).Element.ReadOnly(true)
				})
			}
			count := 2
			g.form.ListHeading(c, "Privacy rules", &count)
			if exclusionsFirst {
				drawExclusions()
			}
			g.form.CardGrid(c, 2, func() {
				g.form.InformationCard(c, patterns.InformationCardOptions{
					Title: "Allowed content", Detail: "Example Editor", Description: "Applies only to matching content.",
					Metadata: []string{"ID a13b4108", "Created 2026-08-18 10:24"},
					Actions: func() {
						g.form.InlineConfirmation(c, controls.InlineConfirmationOptions{TriggerLabel: "Revoke exception", DialogActionsOptions: controls.DialogActionsOptions{ConfirmLabel: "Revoke exception"}})
					},
				})
				g.form.InformationCard(c, patterns.InformationCardOptions{
					Title: "Ignore source", Detail: "Example Browser", Description: "Applies to this application's future entries.",
					Metadata: []string{"ID b27c5419", "Created 2026-08-18 11:35"},
					Actions: func() {
						g.form.InlineConfirmation(c, controls.InlineConfirmationOptions{
							Open: func() bool { return true }, TriggerLabel: "Remove rule", Label: "Remove privacy rule", Prompt: "Remove the rule for Example Browser?",
							DialogActionsOptions: controls.DialogActionsOptions{ConfirmLabel: "Remove rule", CancelLabel: "Cancel"},
						})
					},
				})
			})
			if !exclusionsFirst {
				drawExclusions()
			}
		})
	case "privacy-detection":
		width := float32(490)
		if g.state == "narrow" || g.state == "resized" {
			width = 290
		}
		panel := ui.Column().Style(s.Width(width), s.Gap(8))
		options := []controls.SwitchOption{
			{ID: "phone", Label: "Phone numbers", Checked: ui.NewSignal(true)},
			{ID: "id", Label: "Identity numbers", Checked: ui.NewSignal(false)},
			{ID: "email", Label: "Email addresses", Checked: ui.NewSignal(true)},
			{ID: "secrets", Label: "Secrets", Checked: ui.NewSignal(false)},
			{ID: "password", Label: "Strong passwords", Checked: ui.NewSignal(true)},
		}
		expressions := ui.NewSignal("EXAMPLE-[0-9]+\nproject_[a-z]+")
		panel.Children(func() {
			g.form.Label(c, "Privacy detection")
			g.form.SwitchGroup(c, controls.SwitchGroupOptions{Options: options})
			g.form.Label(c, "Custom detection patterns")
			g.form.ResizableTextArea(c, expressions, controls.FieldOptions{Label: "Patterns", Placeholder: "One pattern per line"}, patterns.IndentedTextArea)
		})
	case "settings-remove":
		ui.Column().Style(s.Width(330), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				g.form.Label(c, "Custom background").Style(s.Grow(1))
				g.form.RemoveButton(c, "Remove background", true, false)
			})
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				g.form.Label(c, "Custom theme").Style(s.Grow(1))
				g.form.RemoveButton(c, "Remove theme", false, false)
			})
		})
	default:
		return false
	}
	return true
}

var historyTypographySamples = []struct{ name, body string }{
	{"short", "Font sample: Wm12 中文"},
	{"wrapped", strings.TrimSpace(strings.Repeat("A clipboard preview can wrap naturally at the card edge. ", 8))},
	{"concealed", "Sensitive content hidden"},
}

func (g *gallery) historyTypographyFixture(c *ui.Context, kit uikit.Kit) {
	size := float32(13)
	switch {
	case g.state == "small":
		size = 11
	case strings.HasSuffix(g.state, "large"):
		size = 18
	case g.state == "custom":
		kit = kit.WithInterfaceFont("Georgia").WithMonospaceFont("Courier New")
	}
	compact := strings.HasPrefix(g.state, "compact")
	gap := float32(4)
	if compact {
		gap = 2
	}
	ui.Column().Style(s.Width(336), s.Gap(gap), s.Align(s.Stretch)).Children(func() {
		for _, sample := range historyTypographySamples {
			summary := sample.body
			if sample.name == "wrapped" && strings.HasSuffix(g.state, "token") {
				summary = strings.Repeat("Ab09", 66)
			}
			kit.HistoryCard(c, uikit.HistoryCardOptions{
				Source: "Editor", Time: "12:30", Summary: summary, TextSize: size,
				Compact: compact, Concealed: sample.name == "concealed",
				Actions: []uikit.HeaderAction{{Icon: "pin", Label: "Pin"}, {Icon: "tag", Label: "Tags"}, {Icon: "hide", Label: "Delete"}},
			}).Label(sample.name)
		}
	})
}

var historyPreviewStatusSamples = []struct{ name, label string }{
	{"loading", "Loading preview…"},
	{"empty", "No text preview available"},
	{"error", "Text preview is currently unavailable"},
	{"reference", ""},
	{"pinned", ""},
}

func (g *gallery) historyPreviewStatusFixture(c *ui.Context, kit uikit.Kit) {
	compact := g.state == "compact"
	gap := float32(4)
	if compact {
		gap = 2
	}
	ui.Column().Style(s.Width(336), s.Gap(gap), s.Align(s.Stretch)).Children(func() {
		for _, sample := range historyPreviewStatusSamples {
			summary := ""
			if sample.label == "" {
				summary = "A clipboard preview keeps the same width when a card is pinned."
			}
			kit.HistoryCard(c, uikit.HistoryCardOptions{
				Source: "Editor", Time: "12:30", Summary: summary, Placeholder: sample.label,
				Compact: compact, Pinned: sample.name == "pinned",
				Actions: []uikit.HeaderAction{{Icon: "pin", Label: "Pin"}, {Icon: "tag", Label: "Tags"}, {Icon: "hide", Label: "Delete"}},
			}).Label(sample.name)
		}
	})
}

func (g *gallery) backupDialogFixture(c *ui.Context, kit uikit.Kit) {
	if g.state == "glass" {
		ui.Column().Style(s.Padding(112, 0, 0)).Children(func() {
			g.parityFixture(c, kit, "settings-data")
		})
	}
	replacing := strings.HasPrefix(g.state, "replace")
	encryptedImport := g.state == "import-encrypted"
	restoring := g.state == "import" || encryptedImport || replacing
	title, path := "Export clipboard history", ""
	if restoring {
		title, path = "Import clipboard history", "C:/Example/clipboard.json"
	}
	if g.state == "encrypted" || g.state == "error" {
		path = "C:/Example/clipboard.dzc"
	}
	open, file := ui.NewSignal(true), ui.NewSignal(path)
	confirmed := ui.NewSignal(g.backupReplaceConfirmed)
	importMode, exportFormat := "merge", "json"
	if replacing {
		importMode = "replace"
	}
	if !restoring && path != "" {
		exportFormat = "encrypted"
	}
	mode, format := ui.NewSignal(importMode), ui.NewSignal(exportFormat)
	kit.BackupDialog(c, open, title, nil, func() {
		if restoring {
			kit.BackupChoices(c, "Import mode", mode, []uikit.SelectOption{
				{Value: "merge", Label: "Merge entries"}, {Value: "replace", Label: "Replace existing entries"},
			}, false, func() { confirmed.Set(false) })
			ui.Show(func() bool { return mode.Get() == "replace" }, func() {
				kit.BackupReplaceConfirmation(c, confirmed, "Confirm replacing clipboard history", false)
			})
		} else {
			kit.BackupChoices(c, "Export format", format, []uikit.SelectOption{
				{Value: "json", Label: "JSON (plain text)"}, {Value: "encrypted", Label: "Encrypted backup"},
			}, false, nil)
			ui.Show(func() bool { return format.Get() == "encrypted" }, func() {
				first, second := ui.NewSignal(""), ui.NewSignal("")
				var message string
				if g.state == "error" {
					message = "Passphrase must be at least 12 characters"
				}
				kit.BackupField(c, uikit.BackupFieldOptions{Label: "Encryption passphrase", Value: first,
					Placeholder: "••••••••••••", Password: true, Error: message})
				kit.BackupField(c, uikit.BackupFieldOptions{Label: "Confirm passphrase", Value: second,
					Placeholder: "••••••••••••", Password: true})
			})
		}
		kit.BackupField(c, uikit.BackupFieldOptions{Label: "File path", Value: file, ReadOnly: true, BrowseLabel: "Browse"})
		if encryptedImport {
			passphrase := ui.NewSignal("")
			kit.BackupField(c, uikit.BackupFieldOptions{Label: "Decryption passphrase", Value: passphrase,
				Placeholder: "••••••••••••", Password: true})
		} else if restoring {
			kit.BackupPreview(c, "Preview entries", []string{"Release checklist", "Example screenshot", "Draft notes"})
		}
	}, func() {
		disabled := func() bool { return file.Get() == "" || (mode.Get() == "replace" && !confirmed.Get()) }
		ui.DynamicOn(disabled, func(blocked bool) {
			kit.BackupActions(c, "Cancel", title, false, blocked, nil, nil)
		})
	})
}
