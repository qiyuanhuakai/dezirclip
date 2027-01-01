package main

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

// A compact ruled layout shares one line between metadata and commands.
// The normal card still owns painting, text highlighting, attachments,
// click/drag, the pin grip and OCR disclosure. Never overlay the body.
func compactTicket(o *patterns.ContentCardOptions, index int, active func() bool) string {
	if o.Reorder == nil && o.Order[0] == patterns.CardSlotLeading {
		o.Leading = func() {
			ink, paper := s.Palette.Accent, s.Palette.Selection
			if o.Selected {
				ink, paper = s.Palette.AccentText, s.Palette.Accent
			}
			ui.Row().Style(s.Width(24), s.Height(24), s.Radius(3), s.Align(s.Center), s.Justify(s.Center), s.Background(paper)).
				PassThrough(true).Children(func() {
				number := fmt.Sprintf("%02d", index+1)
				size := max(8, 14-len(number))
				ui.Text(number).Style(s.SingleLine(true), s.FontSize(float32(size)), s.FontWeight(700), s.TextColor(ink)).
					PassThrough(true)
			})
		}
	}
	title := strings.TrimSpace(o.Heading)
	if o.Muted {
		title = ""
	}
	timeFirst := slices.Index(o.Order, patterns.CardSlotDetail) < slices.Index(o.Order, patterns.CardSlotHeading)
	tags, actions, details := o.Badges, o.Actions, o.Details
	o.Badges, o.Actions, o.TextRows = nil, nil, 1
	// MaxLines(1) alone keeps the widest word. Let unbroken URLs and
	// filenames shrink to the text column without clipping the final glyph.
	// Leave search spans, privacy placeholders and rich media to the kit.
	if !o.Muted && o.Media == nil && o.Rich == nil && o.Match == "" && o.Summary != "" {
		line := strings.Join(strings.Fields(o.Summary), " ")
		o.Media = func(float32) {
			label := ui.Text(line).Style(s.SingleLine(true), s.Width(s.Fill), s.FontSize(o.TextSize)).PassThrough(true)
			if o.TextFont != "" {
				label.Style(s.Font(o.TextFont))
			}
		}
	}
	o.Details = func() {
		if details != nil {
			details()
		}
		ui.Row().Key("compact-meta").Style(s.Width(s.Fill), s.Height(24), s.MinWidth(0), s.Align(s.Center), s.Gap(4)).Children(func() {
			showActions := func() bool {
				return actions != nil && actions.Inline != nil && active != nil && active()
			}
			// Reserve the time independently so long source names can elide.
			ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Overflow(s.ClipX), s.Align(s.Center), s.Gap(5)).PassThrough(true).Children(func() {
				metaText := func(value string) ui.Element {
					return ui.Text(value).Style(s.MinWidth(0), s.SingleLine(true), s.FontSize(11), s.TextColor(s.Palette.TextMuted)).PassThrough(true)
				}
				if timeFirst {
					metaText(o.Detail).Style(s.NoShrink(true))
				}
				if title != "" {
					if timeFirst {
						metaText("·")
					}
					metaText(title)
					if !timeFirst {
						metaText("·")
					}
				}
				if !timeFirst {
					metaText(o.Detail).Style(s.NoShrink(true))
				}
			})
			if len(tags) > 0 || o.MetaTrailing != nil {
				ui.Row().Style(s.MaxWidth(s.Percent(48)), s.MinWidth(0), s.Align(s.Center), s.Gap(4), s.Overflow(s.ClipX)).Hidden(showActions).PassThrough(true).Children(func() {
					if o.MetaTrailing != nil {
						o.MetaTrailing()
					}
					if len(tags) > 0 {
						// Use the tag color as a tab, not behind arbitrary text.
						// Long names elide at the end. The card keeps the full list.
						first := tags[0]
						ui.Row().Style(s.MaxWidth(96), s.MinWidth(0), s.Align(s.Center), s.Gap(4), s.Padding(1, 4),
							s.Background(s.Palette.Surface), s.Radius(2)).PassThrough(true).Children(func() {
							ui.Box().Style(s.Width(5), s.Height(12), s.NoShrink(true), s.Radius(1), s.Background(first.Color))
							ui.Text(first.Name).Style(s.SingleLine(true), s.FontSize(o.BadgeSize), s.TextColor(s.Palette.Text)).PassThrough(true)
						})
						if len(tags) > 1 {
							ui.Text(fmt.Sprintf("+%d", len(tags)-1)).Style(s.NoShrink(true), s.FontSize(11), s.TextColor(s.Palette.TextMuted)).PassThrough(true)
						}
					}
				})
			}
			if actions != nil && actions.Inline != nil {
				ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Justify(s.End)).
					Hidden(func() bool { return !showActions() }).Children(actions.Inline)
			}
		})
	}
	names := make([]string, 0, len(tags))
	for _, tag := range tags {
		names = append(names, tag.Name)
	}
	return strings.Join(names, ", ")
}
