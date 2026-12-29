package acceptance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHeadlessBoundary(t *testing.T) {
	for _, p := range []string{"github.com/egoist/mygo", "github.com/egoist/mygo/ui", "github.com/qiyuanhuakai/deziro-ui/foo", "fyne.io/fyne/v2", "gioui.org/app", "github.com/gotk3/gotk3/gtk", "github.com/jezek/xgb/xtest"} {
		if allowedDependency(p) {
			t.Fatal("accepted toolkit", p)
		}
	}
	for _, p := range []string{"github.com/MoeForge/moego/json", "github.com/MoeForge/moego/base64", "unicode/utf8"} {
		if !allowedDependency(p) {
			t.Fatal(p)
		}
	}
}

func TestSyntheticProfile(t *testing.T) {
	t.Setenv("DEZIRCLIP_DB_PATH", "unsafe")
	t.Setenv("GITHUB_TOKEN", "hidden")
	t.Setenv("DISPLAY", "private")
	p, err := scratch()
	if err != nil {
		t.Fatal(err)
	}
	for _, kv := range p.env {
		if kv == "DEZIRCLIP_DB_PATH=unsafe" || strings.HasPrefix(kv, "GITHUB_TOKEN=") || strings.HasPrefix(kv, "DISPLAY=") {
			t.Fatal("unsafe environment")
		}
	}
	if !filepath.IsAbs(p.db) || !strings.HasPrefix(p.db, p.dir+string(filepath.Separator)) {
		t.Fatal("unsafe db")
	}
	if err = p.close(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(p.dir); !os.IsNotExist(err) {
		t.Fatal("fixture leaked")
	}
}
func TestTimeout(t *testing.T) {
	if os.Getenv("DZC_CHILD_HOLD") == "1" {
		time.Sleep(30 * time.Second)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	s := suite{Context: ctx}
	start := time.Now()
	if err = s.invoke(t.TempDir(), append(os.Environ(), "DZC_CHILD_HOLD=1"), exe, "-test.run=^TestTimeout$"); err == nil || !errors.Is(ctx.Err(), context.DeadlineExceeded) || time.Since(start) > 8*time.Second {
		t.Fatal("child timeout not enforced", err)
	}
}
func TestUniqueCases(t *testing.T) {
	seen := map[string]bool{}
	for _, sc := range scenarios() {
		if seen[sc.name] || sc.name == "" || sc.minutes < 1 || sc.run == nil {
			t.Fatal(sc.name)
		}
		seen[sc.name] = true
	}
}
