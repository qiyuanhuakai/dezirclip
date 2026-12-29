// Added via go test -overlay to an immutable Native source checkout.
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSignedReleaseCompatibility(t *testing.T) {
	data, err := os.ReadFile(os.Getenv("DZC_SIGNED_FIXTURES"))
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []struct{ Path, Version, Public, Signature string }
	if err = json.Unmarshal(data, &fixtures); err != nil || len(fixtures) == 0 {
		t.Fatal("missing signed fixtures")
	}
	for _, fixture := range fixtures {
		name := filepath.Base(fixture.Path)
		t.Run(name, func(t *testing.T) {
			f, err := os.Open(fixture.Path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := verifyMyGoUpdate(f, fixture.Public, fixture.Signature, fixture.Version, name); err != nil {
				t.Fatal(err)
			}
			if _, err := f.Seek(1, 0); err != nil {
				t.Fatal(err)
			}
			if verifyMyGoUpdate(f, fixture.Public, fixture.Signature, fixture.Version, name) == nil {
				t.Fatal("truncated artifact accepted")
			}
			for _, change := range []struct{ name, version, key, sig string }{
				{name + ".other", fixture.Version, fixture.Public, fixture.Signature},
				{name, fixture.Version + ".1", fixture.Public, fixture.Signature},
				{name, fixture.Version, "", fixture.Signature},
				{name, fixture.Version, fixture.Public, ""},
			} {
				if _, err := f.Seek(0, 0); err != nil {
					t.Fatal(err)
				}
				if verifyMyGoUpdate(f, change.key, change.sig, change.version, change.name) == nil {
					t.Fatal("wrong identity accepted")
				}
			}
			if verifyMyGoUpdate(strings.NewReader(""), fixture.Public, fixture.Signature, fixture.Version, name) == nil {
				t.Fatal("empty file accepted")
			}
		})
	}
}
