package main

import (
	"bytes"
	"image"
	"image/color"
	stdpng "image/png"
	"reflect"
	stdregexp "regexp"
	"testing"

	"github.com/MoeForge/moego/png"
	"github.com/MoeForge/moego/regexp"
)

func TestPreviewPixelAndMatcherParity(t *testing.T) {
	for _, pattern := range []string{`[a-z]+`, `^[a-z]{4,}$`, `^(?:\p{Han}){4,}$`, `^:([^:]+):$`, `^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?$`, "["} {
		old, e1 := stdregexp.Compile(pattern)
		next, e2 := regexp.Compile(pattern)
		if (e1 == nil) != (e2 == nil) {
			t.Fatalf("different compilation of %s", pattern)
		}
		if e1 != nil {
			continue
		}
		for _, input := range []string{"a", "0.5.0-rc.1", "test words", "快乐微笑", "中文🇨🇳", ":eyes:", ":code::", "\xff", ""} {
			if !reflect.DeepEqual(old.FindAllStringSubmatchIndex(input, -1), next.FindAllStringSubmatchIndex(input, -1)) {
				t.Fatalf("mismatch %q %q", input, pattern)
			}
		}
	}

	img := image.NewNRGBA(image.Rect(0, 0, 33, 19))
	for y := 0; y < 19; y++ {
		for x := 0; x < 33; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 5), G: uint8(y * 7), B: 0xa0, A: uint8(x * y)})
		}
	}
	var encoded bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed, KeepColorType: true}
	if err := encoder.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	decoded, err := stdpng.Decode(bytes.NewReader(encoded.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(img, decoded) {
		t.Fatal("preview dimensions, pixel data or color model changed")
	}
	for _, n := range []int{0, 1, 8, len(encoded.Bytes()) / 2, len(encoded.Bytes())} {
		bad := encoded.Bytes()[:n]
		_, e1 := stdpng.Decode(bytes.NewReader(bad))
		_, e2 := png.Decode(bytes.NewReader(bad))
		if (e1 == nil) != (e2 == nil) {
			t.Fatalf("different decoding status at %d", n)
		}
	}
}
