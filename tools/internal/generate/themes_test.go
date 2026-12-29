package generate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestThemeRoundTrip(t *testing.T) {
	root := t.TempDir()
	const catalog = `{"default":"bay","themes":[{"id":"bay","labelKey":"bay_label"}]}`
	const recipe = `{"format":"deziro-compiled-theme","schemaVersion":1,"id":"bay","license":"LicenseRef-MITNC-1.0 OR GPL-3.0-only","name":"湾","author":"a","colors":{"ok":true}}`
	const panel = `{"material":"blur"}`
	put(t, root, "design/themes.json", catalog)
	opts := Options{Native: filepath.Join(root, "native"), Presets: filepath.Join(root, "presets")}
	put(t, opts.Presets, "recipes/bay.json", recipe)
	put(t, opts.Presets, "recipes/skins/bay.json", panel)
	put(t, opts.Native, "examples/iris/recipe.json", strings.Replace(recipe, "bay", "iris", 1))
	put(t, opts.Native, "examples/iris/native.json", `{"requires":["assets","motion","contrast"],"layers":[{"paint":{"asset":"a"}},{"paint":{"color":"b"}}]}`)
	for _, path := range []string{"themecontract/native.json", "themecontract/cases.json", "examples/iris/assets/iris.svg", "examples/iris/assets/grain.png"} {
		put(t, opts.Native, path, "test")
	}
	if n, e := Run(root, "themes", opts); e != nil || n != 9 {
		t.Fatal(n, e)
	}
	if _, e := Run(root, "themes", Options{Check: true}); e != nil {
		t.Fatal(e)
	}
	for _, f := range []struct{ path, yes, no string }{
		{"design/themes/bay.theme.json", "GPL-3.0-only", "LicenseRef"},
		{"design/themes/iris.theme.json", "contrast", `"asset"`},
		{"design/iris/theme.json", `"asset"`, "unused"},
		{"crates/dzc-core/src/domain/builtin_themes.rs", `Some("acrylic")`, "Some(\"blur\")"},
	} {
		data, e := os.ReadFile(filepath.Join(root, f.path))
		if e != nil || !strings.Contains(string(data), f.yes) || strings.Contains(string(data), f.no) {
			t.Fatal(f.path, e, string(data))
		}
	}
	opts.Check = true
	for _, bad := range []string{strings.Replace(recipe, "LicenseRef", "Other", 1), strings.Replace(recipe, "bay", "wrong", 1), strings.Replace(recipe, "true", "false", 1)} {
		put(t, opts.Presets, "recipes/bay.json", bad)
		if _, e := Run(root, "themes", opts); e == nil {
			t.Fatal(bad)
		}
	}
	put(t, opts.Presets, "recipes/bay.json", recipe)
	if _, e := Run(root, "themes", opts); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{strings.Replace(catalog, "bay", "absent", 1), strings.ReplaceAll(catalog, "bay", "../bay"), strings.Replace(catalog, "[{", `[{"id":"bay","labelKey":"first"},{`, 1)} {
		put(t, root, "design/themes.json", bad)
		if _, e := Run(root, "themes", Options{}); e == nil {
			t.Fatal(bad)
		}
	}
}
