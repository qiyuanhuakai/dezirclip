package protocol

import (
	"reflect"
	"strings"
	"testing"
)

func TestDirectObject(t *testing.T) {
	type item struct {
		N uint64 `json:"n"`
	}
	type row struct {
		Items []item `json:"items"`
	}
	typ := reflect.TypeOf(row{})
	for _, test := range []struct {
		s  string
		ok bool
	}{
		{`{"items":[{"n":1},{"n":2}]}`, true},
		{`{"items":[{"N":1}]}`, false},
		{`{"items":[{"n":1,"n":2}]}`, false},
		{`{"items":[{"n":1,"\u006e":2}]}`, false},
		{`{"items":[{"n":1,"extra":2}]}`, false},
		{`{"items":null,"items":[]}`, false},
		{`{"ITEMS":[],"items":null}`, false},
	} {
		if directObject([]byte(test.s), typ) != test.ok {
			t.Errorf("wrong projection choice for %s", test.s)
		}
	}
}

func TestLargeFramesKeepExactTagsAndOwnedData(t *testing.T) {
	pad := strings.Repeat("A", 4096)
	body := `{"data_base64":"` + pad + `","next_offset":3072,"finished":true}`
	exact := []byte(body)
	var chunk ScreenChunk
	if err := Decode("ScreenChunk", exact, &chunk); err != nil {
		t.Fatal(err)
	}
	clear(exact)
	if chunk.DataBase64 != pad {
		t.Fatal("data retained borrowed frame bytes")
	}
	altered := []byte(body[:len(body)-1] + `,"DATA_BASE64":"alias"}`)
	var other ScreenChunk
	if err := Decode("ScreenChunk", altered, &other); err == nil && other.DataBase64 != pad {
		t.Fatal("field alias overwrote data")
	}
}
