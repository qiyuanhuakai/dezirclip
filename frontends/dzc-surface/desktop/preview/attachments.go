package preview

import (
	"bytes"
	"github.com/MoeForge/moego/base64"
	"html"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"path/filepath"
	"github.com/MoeForge/moego/regexp"
	"strings"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

const (
	attachmentLimit = 256
	thumbnailLimit  = 4
	thumbnailSide   = 1024
)

var attachmentFigure = regexp.MustCompile(`<figure>(?:<img src="data:image/png;base64,([A-Za-z0-9+/=]+)" alt="[^"]*">)?<figcaption>([^<]*)</figcaption></figure>`)

// ParseAttachments maps local thumbnails and names from the clipboard's
// canonical markup, or uses the supplied filename list if the markup differs.
// Thumbnail bytes are valid only during makeRow; nil means no thumbnail.
func ParseAttachments[T any](markup, names string, makeRow func(name string, thumbnail []byte) T) []T {
	if len(markup) <= 2*1024*1024 {
		matches := attachmentFigure.FindAllStringSubmatchIndex(markup, attachmentLimit)
		if isCanonicalAttachmentMarkup(matches, len(markup)) {
			rows := make([]T, 0, len(matches))
			for i, match := range matches {
				name := html.UnescapeString(markup[match[4]:match[5]])
				if i < thumbnailLimit && match[2] >= 0 {
					raw := readAttachmentThumbnail(markup[match[2]:match[3]])
					rows = append(rows, makeRow(name, raw))
					clear(raw)
				} else {
					rows = append(rows, makeRow(name, nil))
				}
			}
			return rows
		}
	}
	var rows []T
	for name := range strings.SplitSeq(names, "\n") {
		if name != "" {
			rows = append(rows, makeRow(filepath.Base(strings.ReplaceAll(name, "\\", "/")), nil))
			if len(rows) == attachmentLimit {
				break
			}
		}
	}
	return rows
}

func isCanonicalAttachmentMarkup(matches [][]int, length int) bool {
	offset := 0
	for _, match := range matches {
		if match[0] != offset {
			return false
		}
		offset = match[1]
	}
	return offset > 0 && offset == length
}

func readAttachmentThumbnail(encoded string) []byte {
	if len(encoded) > 768*1024 {
		return nil
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err == nil {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
		if err == nil && cfg.Width > 0 && cfg.Height > 0 && cfg.Width <= thumbnailSide && cfg.Height <= thumbnailSide {
			return raw
		}
	}
	clear(raw)
	return nil
}
