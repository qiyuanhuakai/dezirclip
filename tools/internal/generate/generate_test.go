package generate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, name)
	if e := os.MkdirAll(filepath.Dir(p), 0755); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(p, []byte(content), 0644); e != nil {
		t.Fatal(e)
	}
}

func TestDictionaryRejectsInvalidInputs(t *testing.T) {
	for _, raw := range []string{`{"k":"a","k":"b"}`, `{"k":"a","\u006b":"b"}`, `{"x":" "}`, `{"k":null}`, `{"k":42}`, `{"k":"a"}{}`, `[]`, `{"k":"a"`} {
		if _, err := dictionary([]byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestTranslations(t *testing.T) {
	root := t.TempDir()
	put(t, root, desktop+"/native_main_example.go", `package main
 // n.text("comment")
 func f(){ n.text( "first", "fallback" );n.text(setting.LabelKey) }`)
	put(t, root, native+"/second.go", `package native;func f(){text("second")}`)
	put(t, root, native+"/extra_test.go", `package native;func test(){text("test_only")}`)
	put(t, root, "protocol/settings.catalog.json", `{"group":[{"labelKey":"setting","optionLabelKeys":{"a":"option"}}],"desktopSnapshotExtraKeys":["skip"]}`)
	put(t, root, "design/themes.json", `{"themes":[{"labelKey":"theme"}]}`)
	const data = `{"first":"<A>&\n{a} {b}","second":"符號","setting":"S","option":"O","theme":"T","unused":"keep it"}`
	for _, lang := range []string{"zh", "tw", "en"} {
		put(t, root, "design/locales/"+lang+".json", data)
	}
	path := filepath.Join(root, desktop, "native-main-messages.json")
	if _, err := Run(root, "i18n", Options{Check: true}); err == nil {
		t.Fatal("missing output")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("check created output")
	}
	if _, err := Run(root, "i18n", Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(root, "i18n", Options{Check: true}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`<A>&\n{a} {b}`, "符號", "setting", "option", "theme"} {
		if strings.Count(string(b), s) != 3 {
			t.Fatal(s, string(b))
		}
	}
	if strings.Contains(string(b), "unused") {
		t.Fatal("unused key embedded")
	}
	for _, invalid := range []string{strings.Replace(data, "{a}", "{c}", 1), strings.Replace(data, "{b}", "{a}", 1), strings.Replace(data, "first", "missing", 1)} {
		put(t, root, "design/locales/tw.json", invalid)
		if _, err := Run(root, "i18n", Options{}); err == nil {
			t.Fatal(invalid)
		}
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(b) {
		t.Fatal("invalid input changed output")
	}
}

func TestEmoji(t *testing.T) {
	root := t.TempDir()
	const dst = "frontends/dzc-surface/internal/characterassets/previews/"
	src := filepath.Join("..", "..", "..", "assets", "catalogs")
	if err := os.CopyFS(filepath.Join(root, catalogDir), os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	if n, err := Run(root, "emoji", Options{}); err != nil || n != 17 {
		t.Fatal(n, err)
	}
	if _, err := Run(root, "emoji", Options{Check: true}); err != nil {
		t.Fatal(err)
	}
	put(t, root, dst+"flags.png", "stale")
	if _, err := Run(root, "emoji", Options{Check: true}); err == nil {
		t.Fatal("stale file")
	}
	if b, _ := os.ReadFile(filepath.Join(root, dst+"flags.png")); string(b) != "stale" {
		t.Fatal("check wrote output")
	}
	if _, err := Run(root, "emoji", Options{}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ path, data, want string }{
		{catalogDir + "flags.json", "[]", "order changed"},
		{catalogDir + "emoji.json", `{"emoji":[{"id":"flags","entries":[{"value":"X"}]}],"symbols":[{"entries":[{"value":""}]}]}`, "single code point"},
		{artDir + "flags.png", "not a valid PNG", "flag atlas"},
		{artDir + "basic.otf", "invalid font", "basic.otf"},
		{artDir + "MUSIC-OFL.txt", "", "invalid character asset"},
	} {
		original, err := os.ReadFile(filepath.Join(root, test.path))
		if err != nil {
			t.Fatal(err)
		}
		put(t, root, test.path, test.data)
		if _, err := Run(root, "emoji", Options{Check: true}); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %v", test.path, err)
		}
		put(t, root, test.path, string(original))
	}
	cat, err := os.ReadFile(filepath.Join(root, catalogDir+"emoji.json"))
	if err != nil {
		t.Fatal(err)
	}
	put(t, root, catalogDir+"emoji.json", strings.Replace(string(cat), `"symbols":[`, `"symbols":[{"entries":[{"value":"\udbff\udfff"}]},`, 1))
	if _, err := Run(root, "emoji", Options{Check: true}); err == nil || !strings.Contains(err.Error(), "missing previews") {
		t.Fatalf("missing glyph: %v", err)
	}
	put(t, root, catalogDir+"emoji.json", string(cat))
	put(t, root, dst+"extra", "unexpected")
	if _, err := Run(root, "emoji", Options{Check: true}); err == nil {
		t.Fatal("extra file")
	}
}
