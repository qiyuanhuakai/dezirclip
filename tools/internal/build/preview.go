package build

import (
	"fmt"
	"github.com/MoeForge/moego/png"
	"os"
	"path/filepath"

	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/ojson"
)

// Preview renders the fixture views without starting a desktop or Service.
// The Rust reader bounds and snapshots the source before the Go renderer sees it.
func Preview(root, source, out string) ([]string, error) {
	source, err := filepath.Abs(source)
	if err != nil {
		return nil, err
	}
	out, err = filepath.Abs(out)
	if err != nil {
		return nil, err
	}
	if _, err = os.Lstat(out); !os.IsNotExist(err) {
		return nil, fmt.Errorf("supply a new preview directory: %s", out)
	}
	tmp, err := os.MkdirTemp("", "dzc-native-preview-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	run := func(args ...string) (string, error) {
		base := []string{"run", "--quiet", "--locked", "-p", "dzc-cli", "--bin", "dzc", "--", "theme"}
		return capture(root, "cargo", append(base, args...)...)
	}
	snapshot := filepath.Join(tmp, "theme.json")
	if _, err = run("compile", source, "--target", "v3", "--output", snapshot); err != nil {
		return nil, err
	}
	report, err := run("validate", snapshot, "--json")
	if err != nil {
		return nil, err
	}
	var info struct{ Base string }
	if err = json.Unmarshal([]byte(report), &info); err != nil || info.Base == "" {
		return nil, fmt.Errorf("missing validated theme base")
	}
	data, err := os.ReadFile(snapshot)
	if err != nil {
		return nil, err
	}
	data, err = ojson.SetBytes(data, "base", info.Base)
	if err != nil {
		return nil, err
	}
	wire := filepath.Join(tmp, "entry.json")
	if err = os.WriteFile(wire, data, 0600); err != nil {
		return nil, err
	}
	dir := filepath.Join(tmp, "images")
	if err = os.Mkdir(dir, 0700); err != nil {
		return nil, err
	}
	goTool := os.Getenv("DZC_GO")
	if goTool == "" {
		goTool = "go"
	}
	env := []string{"GOWORK=off", "GOFLAGS=", "DZC_THEME_PREVIEW_SOURCE=" + wire, "DZC_THEME_PREVIEW_DIR=" + dir}
	if err = compile(filepath.Join(root, frontend), env, goTool, []string{"test", "-mod=readonly", "-count=1", "-run", "^TestNativeThemePreview$", "./cmd/dzc-desktop"}); err != nil {
		return nil, err
	}
	panes := []string{"history", "compact", "settings", "appearance"}
	if ojson.GetBytes(data, "native.material").String() != "opaque" {
		panes = append(panes, "wallpaper")
	}
	var names []string
	for _, mode := range []string{"light", "dark"} {
		for _, pane := range panes {
			name := mode + "-" + pane + ".png"
			f, err := os.Open(filepath.Join(dir, name))
			if err != nil {
				return nil, err
			}
			_, err = png.Decode(f)
			f.Close()
			if err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			names = append(names, name)
		}
	}
	if err = os.Mkdir(out, 0755); err != nil {
		return nil, err
	}
	if err = os.CopyFS(out, os.DirFS(dir)); err != nil {
		return nil, err
	}
	return names, nil
}
