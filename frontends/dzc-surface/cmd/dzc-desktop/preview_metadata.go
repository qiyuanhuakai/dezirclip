package main

import (
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/native"
)

func previewSourceImage(source string) ui.ImageSource {
	return native.PreviewImage(source)
}

func decodePreviewSource(source string, maxEncoded int) ui.ImageSource {
	return native.DecodePreviewImage(source, maxEncoded)
}
