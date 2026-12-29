package protocol

import (
	"bytes"
	stdbase64 "encoding/base64"
	stdjson "encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/MoeForge/moego/base64"
	"github.com/MoeForge/moego/json"
)

// The wire validator still runs before typed decoding, so these check codec
// parity in addition to (not in place of) the cross-language fixtures.
func TestJSONCompatibility(t *testing.T) {
	type message struct {
		Name  *string         `json:"name"`
		Token uint64          `json:"token"`
		Raw   json.RawMessage `json:"raw"`
	}
	for _, s := range []string{
		`{}`, `null`, `{"name":null}`, `{"name":"a","name":"b"}`, `{"name":"a","NAME":"b"}`, `{"NaME":"b","name":"a"}`,
		`{"name":"\ud83d\ude00","token":18446744073709551615}`, `{"name":"\ud800"}`, `{"name":"\udc01"}`,
		"{\"name\":\"\xff\"}", `{"token":-1}`, `{"token":18446744073709551616}`, `{"token":1e4}`,
		`{"raw": [ {"a": 42} ]}`, `{"raw":null}`, `{"raw":"世界"}`, `{"token":}`, `{}{}`,
		`{"raw":` + strings.Repeat("[", MaxJSONDepth+1) + "1" + strings.Repeat("]", MaxJSONDepth+1) + "}",
	} {
		var old, got message
		before := stdjson.Unmarshal([]byte(s), &old)
		after := json.Unmarshal([]byte(s), &got)
		if (before == nil) != (after == nil) || before == nil && !reflect.DeepEqual(old, got) {
			t.Errorf("typed decoding mismatch for %q: %v %v", s, before, after)
		}
		a, err := stdjson.Marshal(old)
		b, err2 := json.Marshal(old)
		if (err == nil) != (err2 == nil) || !bytes.Equal(a, b) {
			t.Errorf("encoding mismatch for %q", s)
		}
	}
	// A result outlives the reassembly buffer, which is wiped on return.
	input := []byte(`{"name":"outside","raw":{"x":"valid"}}`)
	var got message
	if err := json.Unmarshal(input, &got); err != nil {
		t.Fatal(err)
	}
	clear(input)
	if got.Name == nil || *got.Name != "outside" || string(got.Raw) != `{"x":"valid"}` {
		t.Fatal("result aliases the input frame")
	}
}

// Struct field indexes above four decimal digits previously escaped the
// encoder's small-type paths. Exercise the same input on amd64 and arm64.
func TestWideStructCodec(t *testing.T) {
	if testing.Short() {
		t.Skip("wide type construction")
	}
	fields := make([]reflect.StructField, 10024)
	for i := range fields {
		fields[i] = reflect.StructField{Name: "F" + strconv.Itoa(i), Type: reflect.TypeOf(uint32(0))}
	}
	value := reflect.New(reflect.StructOf(fields)).Elem()
	for i := range fields {
		value.Field(i).SetUint(uint64(i))
	}
	a, err := stdjson.Marshal(value.Interface())
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(value.Interface())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("wide struct encoding differs")
	}
}

func TestStrictBase64Compatibility(t *testing.T) {
	cases := []string{"", "Zg==", "Zh==", "Zm8=", "Zm9=", "Zm9v", "Zg=", "=Zg=", "Zg===", "Zm9v!!", "A", "QQ\r\n==", "Zm9vZg===", "Zm9vZg==junk", "/w==", "_w==", "/x=="}
	for _, n := range []int{1, 2, 3, 15, 16, 17, 31, 32, 33, 63, 64, 65, 191 << 10, 192 << 10, (192 << 10) + 1} {
		b := bytes.Repeat([]byte{0xa9}, n)
		encoded := stdbase64.StdEncoding.EncodeToString(b)
		if base64.StdEncoding.EncodeToString(b) != encoded {
			t.Fatalf("wrong encoding at %d", n)
		}
		cases = append(cases, encoded, encoded[:len(encoded)/2]+"*"+encoded[len(encoded)/2+1:])
	}
	for i, s := range cases {
		before, err1 := stdbase64.StdEncoding.Strict().AppendDecode([]byte("keep"), []byte(s))
		after, err2 := base64.StdEncoding.Strict().AppendDecode([]byte("keep"), []byte(s))
		if (err1 == nil) != (err2 == nil) || !bytes.Equal(before, after) {
			t.Errorf("case %d: partial decode %d/%d, %v/%v", i, len(before), len(after), err1, err2)
		}
	}
}

func BenchmarkScreenFrame(b *testing.B) {
	for _, size := range []int{64, 192 << 10} {
		chunk := ScreenChunk{DataBase64: stdbase64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x61}, size)), NextOffset: uint32(size), Finished: true}
		payload, err := stdjson.Marshal(chunk)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var result ScreenChunk
				if err := Decode("ScreenChunk", payload, &result); err != nil || result != chunk {
					b.Fatal("screen frame integrity", err)
				}
			}
		})
	}
}
