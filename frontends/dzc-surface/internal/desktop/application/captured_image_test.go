package application

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestCapturePNGNegotiation(t *testing.T) {
	input := bytes.Repeat([]byte("x"), 5<<20)
	size := uint32(len(input))
	raw, err := capturePNGBody(input, &size)
	if err != nil || len(raw) != len(input) || &raw[0] != &input[0] {
		t.Fatal("PNG input copied or altered")
	}
	// A 0.4.x service ignores png_bytes and returns no acknowledgement.
	legacy, err := capturePNGBody(input, nil)
	if err != nil {
		t.Fatal(err)
	}
	var body protocol.GeneratedBody
	if err := json.Unmarshal(legacy, &body); err != nil || body.Kind != "image" || body.Text != "data:image/png;base64,"+base64.StdEncoding.EncodeToString(input) {
		t.Fatal("legacy body changed")
	}
	const maxChunk = 192 << 10
	count := func(n int) int { return (n + maxChunk - 1) / maxChunk }
	if count(len(raw)) != 27 || count(len(legacy)) != 36 {
		t.Fatal("unexpected number of capture writes")
	}
	for _, mismatch := range []uint32{0, size - 1, size + 1} {
		if _, err = capturePNGBody(input, &mismatch); err == nil {
			t.Fatal("inconsistent acknowledgement accepted")
		}
	}
}
