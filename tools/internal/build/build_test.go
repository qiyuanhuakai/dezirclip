package build

import (
	"slices"
	"strings"
	"testing"
)

func TestProductionTargets(t *testing.T) {
	t.Setenv("DZC_APPIMAGE_BUILDER", "1")
	for _, platform := range []string{"pc-windows-msvc", "unknown-linux-gnu", "apple-darwin"} {
		for _, cpu := range []string{"x86_64", "aarch64"} {
			target, err := resolve(cpu + "-" + platform)
			if err != nil {
				t.Fatal(err)
			}
			args := target.desktopArgs(expected{Target: target.triple}, "public", "private dir/surface.mod", "app")
			for _, want := range []string{"-mod=readonly", "-modfile=private dir/surface.mod", "-tags=mygo_nodownload,mygo_noinspector", "-trimpath", "-buildvcs=false"} {
				if !slices.Contains(args, want) {
					t.Fatal(want)
				}
			}
			flags := args[slices.Index(args, "-ldflags")+1]
			if !strings.Contains(flags, "github.com/egoist/mygo.production=1") || !strings.Contains(flags, "main.nativeUpdaterPublicKey=public") || strings.Contains(flags, "-H=windowsgui") != (target.os == "windows") || strings.Contains(flags, "-r=$ORIGIN/..:$ORIGIN") != (target.os == "linux") {
				t.Fatal(flags)
			}
			cargo := target.cargo(false)
			if !slices.Contains(cargo, "--lib") || !slices.Contains(cargo, "dzc-native-tools") {
				t.Fatal(cargo)
			}
			if !slices.Contains(cargo, "--locked") || !slices.Contains(cargo, "--release") || slices.Contains(target.cargo(true), "--release") || slices.Contains(cargo, "dzc-darwin-host") != (target.os == "darwin") || slices.Contains(cargo, "dzc-service") != (target.os != "darwin") {
				t.Fatal(cargo)
			}
		}
	}
	if _, err := resolve("x86_64-unknown-linux-musl"); err == nil {
		t.Fatal("unexpected target")
	}
}
func TestIdentity(t *testing.T) {
	const raw = `{"component":"mygo-desktop","component_version":"0.4.4","target":"triple","source_revision":"A","source_state":"verified_checkout","build_id":"id","toolkit_patch_id":"patch","mygo_version":"pin","mygo_source_revision":"rev","protocol_version":{"major":1,"minor":0}}`
	want := expected{"0.4.4", "A", "verified_checkout", "id", "triple", "patch"}
	check := func(b string) error {
		return verifyIdentity([]byte(b), want, "mygo-desktop", map[string]any{"version": "pin", "source_revision": "rev"})
	}
	if err := check(raw); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"mygo-desktop", "0.4.4", "triple", "A", "verified_checkout", "patch", "pin", `"rev"`, `"minor"`} {
		if check(strings.Replace(raw, field, "wrong", 1)) == nil {
			t.Fatal("accepted", field)
		}
	}
}
