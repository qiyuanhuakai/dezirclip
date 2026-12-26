package application

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"testing"
)

func TestThemeChunkBindingAndLimits(t *testing.T) {
	data := bytes.Repeat([]byte("abc"), 100000)
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	read := func(o uint32) (protocol.ThemeChunk, error) {
		return protocol.ThemeChunk{Offset: o, Data: base64.StdEncoding.EncodeToString(data[o:min(int(o)+(128<<10), len(data))])}, nil
	}
	got, err := readThemeParts(hash, len(data), read)
	if err != nil || !bytes.Equal(data, got) {
		t.Fatal("split transfer", err)
	}
	for _, n := range []int{-1, 0, 8<<20 + 1, len(data) + 1, len(data) - 1} {
		if _, err := readThemeParts(hash, n, read); err == nil {
			t.Fatal(n)
		}
	}
	data[len(data)-1] ^= 1
	if _, err := readThemeParts(hash, len(data), read); err == nil {
		t.Fatal("changed archive")
	}
	if _, err := readThemeParts(hash, len(data), func(uint32) (protocol.ThemeChunk, error) { return read(1) }); err == nil {
		t.Fatal("wrong offset")
	}
}
