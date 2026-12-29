package winicon

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestBaselineCOFF(t *testing.T) {
	// v0.4.4 icon fixture. Both digests were obtained with its Python encoder.
	icon, e := os.ReadFile("../../../packaging/icons/icon.ico")
	if e != nil {
		t.Fatal(e)
	}
	for arch, want := range map[string]string{
		"amd64": "56968b5502b9d5059b005f3cb30b492eaada66fd992dd64c4fd76183a6d9c4d4",
		"arm64": "eb6d251250bdd703a3c6ebc4d41fb1997b57f7aad1b5ff16241d7640316bea16",
	} {
		b, e := Object(icon, arch)
		if e != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != want {
			t.Fatal(arch, e)
		}
	}
	for _, bad := range [][]byte{nil, icon[:6], icon[:22], icon[:len(icon)-1]} {
		if _, e := Object(bad, "amd64"); e == nil {
			t.Fatal("accepted truncated input")
		}
	}
	out := filepath.Join(t.TempDir(), "icon.syso")
	if err := Write("../../..", "amd64", out); err != nil {
		t.Fatal(err)
	}
	if err := Write("../../..", "amd64", out); err == nil {
		t.Fatal("overwrote existing resource")
	}
}
