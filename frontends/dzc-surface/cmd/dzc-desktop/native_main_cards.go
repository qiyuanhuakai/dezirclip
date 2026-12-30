package main

import (
	"context"
	"encoding/hex"
	"github.com/MoeForge/moego/json"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/tagedit"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

type nativeCardKey struct {
	id, timestamp int64
	service, kind string
	epoch         uint64
	scale         uint16
	dimension     uint32
}

const (
	cardPixelBudget = 16 << 20
	iconPixelBudget = 2 << 20
)

func (n *nativeMain) updateCardScale(scale float64) {
	if !(scale > 0) {
		return
	}
	value := uint16(math.Round(min(4, max(.5, scale)) * 100))
	if n.cardScale == value {
		return
	}
	previous := n.cardScale
	n.cardScale = value
	if previous == 0 && value == 100 {
		return
	}
	n.invalidateCardMedia(nil)
	if n.presentation != nil {
		for _, row := range n.presentation.rows {
			row.Notify()
		}
	}
}

// Service, authorization and content identity are part of every cache key.
// Quantize the target by display density and card style, so dragging a
// window does not schedule a decode on every single pixel of movement.
func (n *nativeMain) cardKey(row protocol.DesktopEntry) nativeCardKey {
	state := n.history.State()
	scale := n.cardScale
	if scale == 0 {
		scale = 100
	}
	key := nativeCardKey{id: row.Id, timestamp: row.Timestamp, kind: row.ContentType, service: state.ServiceInstanceId, epoch: state.PrivacyEpoch, scale: scale, dimension: historyRichImageDimension}
	if row.ContentType == "image" {
		key = key.thumbnail(n.preferences["app.compact_mode"] == "true")
	}
	return key
}

func (k nativeCardKey) thumbnail(compact bool) nativeCardKey {
	points := uint32(288)
	if compact {
		points = 144
	}
	k.dimension = min(512, max(96, (points*uint32(k.scale)+99)/100))
	return k
}

func (n *nativeMain) iconKey(row protocol.DesktopEntry) nativeCardKey {
	k := n.cardKey(row)
	k.dimension = max(16, (16*uint32(k.scale)+99)/100)
	return k
}

func imageCost(src ui.ImageSource) int {
	if b, ok := src.(*ui.Bitmap); ok && b != nil {
		w, h := b.Size()
		return w * h * 4
	}
	if src != nil {
		return 384 << 10
	}
	return 0
}

func (m nativeCardMedia) byteCost() int {
	total := len(m.summary) + imageCost(m.image)
	for _, a := range m.attachments {
		total += len(a.Name)
		if a.Bitmap != nil {
			total += imageCost(a.Bitmap)
		}
	}
	return total
}

func nativeConcealed(row protocol.DesktopEntry) bool {
	if row.Tags == nil {
		return true
	}
	for _, label := range row.Tags {
		if tagedit.IsReserved(label) {
			return true
		}
	}
	return false
}

func nativeCardSummary(row protocol.DesktopEntry, language nativeLanguage) string {
	if nativeConcealed(row) {
		return language.text("privacy_sensitive_hidden", "Sensitive content hidden")
	}
	return visibleCardSummary(row, language)
}

func visibleCardSummary(row protocol.DesktopEntry, language nativeLanguage) string {
	if row.ContentType == "image" {
		return language.text("image_preview", "Clipboard image")
	}
	if nativeTextPreviewKind(row.ContentType) {
		if summary := nativeReadablePreview(row.Preview); summary != "" {
			return summary
		}
		return nativeReadablePreview(row.Content)
	}
	if row.Preview != "" {
		return row.Preview
	}
	return row.Content
}

func nativeTextPreviewKind(kind string) bool {
	switch kind {
	case "text", "code", "url", "rich_text":
		return true
	default:
		return false
	}
}

func nativeReadablePreview(value string) string {
	first := strings.IndexFunc(value, func(r rune) bool {
		return !unicode.IsSpace(r) && !unicode.In(r, unicode.Cc, unicode.Cf,
			unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
	})
	if first < 0 {
		return ""
	}
	value = value[first:]
	count := 0
	for index := range value {
		if count == 500 {
			return value[:index]
		}
		count++
	}
	return value
}

func (n *nativeMain) cardPresentation(row protocol.DesktopEntry, body *nativeProtectedBody) (summary, placeholder string) {
	if body != nil {
		summary = body.summary
	} else {
		summary = nativeCardSummary(row, n.language())
	}
	if summary != "" || !nativeTextPreviewKind(row.ContentType) {
		return summary, ""
	}
	if body == nil && !nativeConcealed(row) {
		preview, loaded := n.mediaForCard(row)
		switch {
		case loaded && preview.failed:
			return "", n.text("clipboard_preview_unavailable")
		case loaded && preview.summary != "":
			return preview.summary, ""
		case !loaded && n.canLoadCardPreview(row):
			return "", n.text("clipboard_preview_loading")
		}
	}
	return "", n.text("clipboard_preview_empty")
}

type nativeCardMedia struct {
	image       ui.ImageSource
	attachments []patterns.PreviewAttachment
	rich        *patterns.ItemCardRichText
	summary     string
	failed      bool
}

type nativeCardThumbnails struct {
	state  protocol.RuntimeState
	images map[nativeCardKey]*ui.Bitmap
}

func (t nativeCardThumbnails) matches(state protocol.RuntimeState) bool {
	return t.state.ServiceInstanceId != "" && t.state.ServiceInstanceId == state.ServiceInstanceId &&
		t.state.PrivacyEpoch == state.PrivacyEpoch && t.state.HistoryRevision == state.HistoryRevision
}

// A quick reopen can reuse a few completed public thumbnails. The next
// presentation still authorizes and reads its own history page.
func (n *nativeMain) retainCardThumbnails() {
	state := n.history.State()
	if state.ServiceInstanceId == "" {
		return
	}
	retained := nativeCardThumbnails{state: state}
	if !n.private && !n.history.Failed() {
		remaining := 2 << 20
		previous := n.cardThumbnails
		for i := 0; i < min(n.history.Count(), history.PageSize); i++ {
			row := n.history.Row(i)
			if row.Id <= 0 || row.ContentType != "image" || row.IsExternal || nativeConcealed(row) {
				continue
			}
			key := n.cardKey(row)
			var bitmap *ui.Bitmap
			// An opt-in layout can prefer compact cards at a narrow width.
			for _, candidate := range []nativeCardKey{key, key.thumbnail(n.preferences["app.compact_mode"] != "true")} {
				media, _ := n.cardMedia.Lookup(candidate)
				bitmap, _ = media.image.(*ui.Bitmap)
				if bitmap == nil && previous.matches(state) {
					bitmap = previous.images[candidate]
				}
				if bitmap != nil {
					key = candidate
					break
				}
			}
			if bitmap == nil {
				continue
			}
			width, height := bitmap.Size()
			cost := width * height * 4
			if cost <= 0 || cost > remaining {
				continue
			}
			if retained.images == nil {
				retained.images = make(map[nativeCardKey]*ui.Bitmap)
			}
			retained.images[key] = bitmap
			remaining -= cost
		}
	}
	n.cardThumbnails = retained
}

const (
	historyImageEncodedLimit  = 1024 * 1024
	historyRichImageDimension = 480
)

func (n *nativeMain) cardRichText(row protocol.DesktopEntry, protected *nativeProtectedBody) *patterns.ItemCardRichText {
	if row.ContentType != "rich_text" {
		return nil
	}
	if nativeConcealed(row) {
		if protected != nil {
			return protected.rich
		}
		return nil
	}
	preview, _ := n.mediaForCard(row)
	return preview.rich
}

func (n *nativeMain) cardBody(c *ui.Context, cards *patterns.Cards, row protocol.DesktopEntry, protected *nativeProtectedBody, compact bool, textSize float32) func(float32) {
	if nativeConcealed(row) && protected == nil {
		return nil
	}
	if row.ContentType != "image" && !nativeFileCard(row) {
		return nil
	}
	return func(width float32) {
		if row.ContentType == "image" {
			n.imageCardBody(c, cards, row, protected, width, compact)
			return
		}
		var files []patterns.PreviewAttachment
		if protected != nil {
			files = protected.attachments
		} else if row.HtmlContent != nil && *row.HtmlContent != "" {
			files = parsePreviewAttachments(*row.HtmlContent, visibleCardSummary(row, n.language()))
		} else {
			preview, _ := n.mediaForCard(row)
			files = preview.attachments
		}
		if len(files) == 0 {
			files = parsePreviewAttachments("", visibleCardSummary(row, n.language()))
		}
		if len(files) == 0 {
			return
		}
		cards.AttachmentGallery(c, files, patterns.AttachmentGalleryOptions{
			Label: n.text("type_file"), Width: width, TextSize: textSize,
			Compact: compact, Video: row.ContentType == "video",
		})
	}
}

func (n *nativeMain) imageCardBody(c *ui.Context, cards *patterns.Cards, row protocol.DesktopEntry, protected *nativeProtectedBody, width float32, compact bool) {
	options := patterns.CardImageOptions{Width: width, Compact: compact, Label: n.text("native_image_thumbnail")}
	if row.IsExternal && !row.FilePreviewExists {
		options.Missing = n.text("image_deleted")
	} else {
		var loaded bool
		if protected != nil {
			options.Source, loaded = protected.image, true
		} else {
			preview, ready := n.mediaForKey(row, n.cardKey(row).thumbnail(compact))
			options.Source, loaded = preview.image, ready
		}
		if options.Source == nil && loaded {
			options.Unavailable = n.text("clipboard_image_preview_unavailable")
		}
	}
	cards.CardImage(c, options)
}

func (n *nativeMain) canLoadCardPreview(row protocol.DesktopEntry) bool {
	return n.session != nil && n.library != nil && n.history.State().ServiceInstanceId != "" && row.Id != 0
}

func (n *nativeMain) invalidateCardMedia(affected map[int64]struct{}) {
	if affected != nil && len(affected) == 0 {
		return
	}
	var match func(nativeCardKey) bool
	if affected != nil {
		match = func(key nativeCardKey) bool {
			_, changed := affected[key.id]
			return changed
		}
	}
	for key := range n.cardThumbnails.images {
		if match == nil || match(key) {
			delete(n.cardThumbnails.images, key)
		}
	}
	n.cardMedia.Invalidate(match)
	n.cardIcons.cache.Invalidate(match)
}

func (n *nativeMain) mediaForCard(row protocol.DesktopEntry) (nativeCardMedia, bool) {
	return n.mediaForKey(row, n.cardKey(row))
}

func (n *nativeMain) mediaForKey(row protocol.DesktopEntry, key nativeCardKey) (nativeCardMedia, bool) {
	if nativeConcealed(row) {
		return nativeCardMedia{}, false
	}
	preview, loaded := n.cardMedia.Lookup(key)
	if !loaded && row.Id > 0 && row.ContentType == "image" && !row.IsExternal && !nativeConcealed(row) &&
		!n.private && n.cardThumbnails.matches(n.history.State()) {
		if bitmap := n.cardThumbnails.images[key]; bitmap != nil {
			return nativeCardMedia{image: bitmap}, true
		}
	}
	if loaded || !n.canLoadCardPreview(row) {
		return preview, loaded
	}
	session, state, language, library := n.session, n.history.State(), n.language(), n.library
	load := n.cardMedia.Begin(session, key)
	if load == nil {
		// Only a still-mounted row subscribes for the next available slot.
		// A read already in flight will notify its own row on completion.
		if !n.cardMedia.Pending(key) {
			if n.cardCapacity == nil {
				n.cardCapacity = ui.NewSignal(uint64(0))
			}
			n.cardCapacity.Get()
		}
		return nativeCardMedia{}, false
	}
	go func() {
		ctx, cancel := context.WithTimeout(load.Context(), 4*time.Second)
		defer cancel()
		size := key.dimension
		omitText := true
		result, returned, err := library.reader().Entry(ctx, protocol.DesktopEntryParams{
			Id: key.id, ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch,
			ThumbnailDimension: &size, OmitOcrText: &omitText,
		})
		preview := nativeCardMedia{failed: true}
		if err == nil && ctx.Err() == nil && returned.ServiceInstanceId == key.service && returned.PrivacyEpoch == key.epoch && result.Id == key.id && result.Timestamp == key.timestamp &&
			result.ContentType == row.ContentType && !nativeConcealed(result) {
			preview.failed = false
			if nativeTextPreviewKind(row.ContentType) {
				preview.summary = strings.Clone(visibleCardSummary(result, language))
			}
			switch {
			case row.ContentType == "image":
				preview.image = decodePreviewSource(result.Content, historyImageEncodedLimit)
			case result.HtmlContent == nil:
			case row.ContentType == "rich_text":
				preview.rich = patterns.ParseItemCardRichText(*result.HtmlContent)
			default:
				preview.attachments = parsePreviewAttachments(*result.HtmlContent, result.Preview)
			}
		}
		cost := preview.byteCost()
		if cost > cardPixelBudget {
			preview, cost = nativeCardMedia{failed: true}, 0
		}
		n.updateIfChanged(session, func() bool {
			if n.cardMedia.CompleteSized(load, preview, cost, cardPixelBudget) && !n.historyCovered() {
				if n.cardCapacity != nil {
					n.cardCapacity.Notify()
				}
				n.syncHistoryRow(row.Id)
			}
			return false
		})
	}()
	return nativeCardMedia{}, false
}

func (n *nativeMain) cardTags(labels []string) []patterns.ItemCardBadge {
	if len(labels) == 0 {
		return nil
	}
	if n.cardTagColors == nil && !n.readingTagColors && n.session != nil {
		n.loadCardTagColors()
	}
	results := make([]patterns.ItemCardBadge, 0, len(labels))
	for _, name := range labels {
		results = append(results, patterns.ItemCardBadge{Name: name, Color: n.cardTagColor(name)})
	}
	return results
}

func (n *nativeMain) cardTagColor(name string) style.Color {
	if custom, err := hex.DecodeString(strings.TrimPrefix(n.cardTagColors[name], "#")); err == nil && len(custom) == 3 {
		return style.RGB(custom[0], custom[1], custom[2])
	}
	if active := n.importedTheme; active != nil && active.skin != nil {
		// Only auto-assigned tags use a wash. Explicit user colors keep their hue.
		surface := style.Hex(n.preset().Tokens().Panel)
		return surface.Mix(nativeTagColor(name, false), .18)
	}
	return nativeTagColor(name, n.themeBase() == "retro")
}

func (n *nativeMain) loadCardTagColors() {
	n.readingTagColors = true
	session, epoch, revision := n.session, n.history.State().PrivacyEpoch, n.tagColorRevision
	go func() {
		ctx, cancel := context.WithTimeout(session, 4*time.Second)
		defer cancel()
		colors := make(map[string]string)
		if raw, err := n.library.TagColors(ctx, epoch); err == nil {
			_ = json.Unmarshal(raw, &colors)
		}
		n.updateIfChanged(session, func() bool {
			n.readingTagColors = false
			if n.tagColorRevision != revision {
				return false
			}
			if colors == nil {
				colors = map[string]string{}
			}
			n.cardTagColors = colors
			n.tagSuggestionColorsChanged()
			n.syncHistoryView()
			return !n.historyCovered()
		})
	}()
}

// Keep the historical UTF-16 color assignment for tags without a saved color.
func nativeTagColor(name string, retro bool) style.Color {
	var hash int64
	for _, code := range utf16.Encode([]rune(name)) {
		hash = int64(code) + int64(int32(hash)<<5) - hash
	}
	hue := math.Abs(math.Mod(float64(hash)*137.508+float64(int32(hash)>>3), 360)) / 30
	saturation, lightness := .8, .55
	if retro {
		saturation, lightness = .6, .4
	}
	component := func(offset float64) uint8 {
		k := math.Mod(offset+hue, 12)
		value := lightness - saturation*min(lightness, 1-lightness)*max(-1, min(k-3, 9-k, 1))
		return uint8(math.Round(value * 255))
	}
	return style.RGB(component(0), component(8), component(4))
}
