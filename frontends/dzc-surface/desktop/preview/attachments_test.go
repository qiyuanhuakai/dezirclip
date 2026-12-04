package preview

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"
)

func attachmentMarkup(name, encoded string) string {
	return `<figure><img src="data:image/png;base64,` + encoded +
		`" alt=""><figcaption>` + name + `</figcaption></figure>`
}

func attachmentImage(t *testing.T, width int) []byte {
	t.Helper()
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, image.NewRGBA(image.Rect(0, 0, width, 1))); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestParseAttachmentsKeepsLocalThumbnailsBounded(t *testing.T) {
	pixels := attachmentImage(t, 2)
	small := base64.StdEncoding.EncodeToString(pixels)
	wide := base64.StdEncoding.EncodeToString(attachmentImage(t, thumbnailSide+1))
	huge := strings.Repeat("A", 768*1024+4)
	input := attachmentMarkup("a &amp; b.png", wide) + attachmentMarkup("c.png", huge) +
		strings.Repeat(attachmentMarkup("d.png", small), 3)
	var seen [][]byte
	result := ParseAttachments(input, "fallback.png", func(name string, thumbnail []byte) string {
		if thumbnail != nil {
			if !bytes.Equal(thumbnail, pixels) {
				t.Fatalf("unexpected thumbnail for %s", name)
			}
			seen = append(seen, thumbnail)
		}
		return name
	})
	if len(result) != 5 || result[0] != "a & b.png" || len(seen) != 2 {
		t.Fatalf("got %v and %d thumbnails", result, len(seen))
	}
	for _, raw := range seen {
		if bytes.Count(raw, []byte{0}) != len(raw) {
			t.Fatal("thumbnail buffer was retained without clearing")
		}
	}
}

func TestParseAttachmentsFallsBackWithoutDecodingPartialMarkup(t *testing.T) {
	figure := attachmentMarkup("local.png", base64.StdEncoding.EncodeToString(attachmentImage(t, 1)))
	for _, input := range []string{
		figure + " ",
		`<figure><img src="https://example.invalid/a.png"><figcaption>Remote</figcaption></figure>`,
		strings.Repeat(figure, attachmentLimit+1),
		strings.Repeat(" ", 2*1024*1024+1),
	} {
		names := ParseAttachments(input, "C:\\Docs\\report.pdf\n\n"+strings.Repeat("/home/user/note.txt\n", 300),
			func(name string, thumbnail []byte) string {
				if thumbnail != nil {
					t.Fatal("decoded a thumbnail from noncanonical markup")
				}
				return name
			})
		if len(names) != attachmentLimit || names[0] != "report.pdf" || names[1] != "note.txt" {
			t.Fatalf("unexpected filename fallback %v", names)
		}
	}
}
