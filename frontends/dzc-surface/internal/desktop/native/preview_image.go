package native

import (
	"bytes"
	"github.com/MoeForge/moego/base64"
	"image"
	"github.com/MoeForge/moego/png"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

func PreviewImage(source string) ui.ImageSource {
	return DecodePreviewImage(source, 384*1024)
}

func DecodePreviewImage(source string, maxEncoded int) ui.ImageSource {
	return decodePreview(source, maxEncoded, 0)
}

// PreviewIcon bounds the resident pixel buffer by the rendered icon size.
func PreviewIcon(source string, side int) ui.ImageSource {
	return decodePreview(source, 384*1024, max(16, min(side, 64)))
}

func decodePreview(source string, maxEncoded, side int) ui.ImageSource {
	header, encoded, ok := strings.Cut(source, ",")
	if !ok || !strings.HasPrefix(header, "data:image/") || !strings.HasSuffix(header, ";base64") || len(encoded) > maxEncoded {
		return nil
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil
	}
	defer clear(raw)
	if header == "data:image/svg+xml;base64" {
		vector, err := ui.ParseSVG(raw)
		if err != nil {
			return nil
		}
		width, height := vector.Size()
		if width <= 0 || height <= 0 || width > 4096 || height > 4096 || math.IsNaN(float64(width)) || math.IsNaN(float64(height)) {
			return nil
		}
		return vector
	}
	dimensions, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || dimensions.Width <= 0 || dimensions.Height <= 0 || dimensions.Width > 512 || dimensions.Height > 512 {
		return nil
	}
	if side > 0 {
		bitmap, err := ui.DecodeBitmapScaled(raw, side)
		if err != nil {
			return nil
		}
		return bitmap
	}
	if format == "png" {
		// DecodeBitmap retains its input to restore released GPU textures.
		// Give the preview its own pixels before clearing the encoded bytes.
		decoded, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil
		}
		return ui.NewBitmap(decoded)
	}
	bitmap, err := ui.DecodeBitmap(raw)
	if err != nil {
		return nil
	}
	return bitmap
}
