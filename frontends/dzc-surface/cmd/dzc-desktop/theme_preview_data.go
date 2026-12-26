package main

import (
	"image"
	"image/color"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

// These rows are owned by the isolated preview process. Never request
// a clipboard session, installed applications or a production data source.
func previewHistoryRows() []protocol.DesktopEntry {
	texts := []struct {
		source, content string
		tags            []string
	}{
		{"备忘录", "周五 14:30 设计评审\n带上新一轮字体与配色样张。", []string{"工作"}},
		{"Safari", "https://example.org/field-notes/spring", nil},
		{"邮件", "附件已更新，校对后请直接回复本周的排期。", []string{"待办"}},
		{"终端", "git switch -c feature/reader", nil},
		{"日历", "周末去植物园，东门集合。", []string{"生活"}},
		{"地图", "滨江路 18 号 · 二楼阅读室", nil},
		{"备忘录", "一张卡片，一条清晰的记录。", nil},
	}
	rows := make([]protocol.DesktopEntry, 0, len(texts))
	for i, item := range texts {
		ts := time.Date(2026, 5, 18, 16, 38-i*4, 0, 0, time.Local)
		rows = append(rows, protocol.DesktopEntry{Id: int64(i + 1), SourceApp: item.source, ContentType: "text",
			Preview: item.content, Content: item.content, Timestamp: ts.UnixMilli(), Tags: append([]string{}, item.tags...), IsPinned: i == 0})
	}
	return rows
}

// A local color field with crisp contours. It exercises the same backdrop as
// a user's wallpaper without reading files or capturing the real desktop.
func previewWallpaper() *ui.Bitmap {
	img := image.NewRGBA(image.Rect(0, 0, 420, 610))
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			u, v := float64(x)/420, float64(y)/610
			wave := v + 0.16*math.Sin(4*u+2*v) - 0.18*u
			var c color.RGBA
			switch {
			case math.Hypot(u-0.73, (v-0.16)*610/420) < 0.17:
				c = color.RGBA{255, 188, 123, 255}
			case wave < 0.24:
				c = color.RGBA{108, 190, 211, 255}
			case wave < 0.48:
				c = color.RGBA{25, 139, 160, 255}
			case wave < 0.63:
				c = color.RGBA{108, 209, 186, 255}
			case wave < 0.72:
				c = color.RGBA{253, 217, 165, 255}
			default:
				c = color.RGBA{42, 106, 137, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return ui.NewBitmap(img)
}
