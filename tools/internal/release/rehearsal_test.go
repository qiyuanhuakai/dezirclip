package release

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLostResponsesAndRollback(t *testing.T) {
	for _, event := range []string{"upload", "seal", "publish", "stage", "backup", "before-activate", "activate"} {
		t.Run(event, func(t *testing.T) {
			dir := t.TempDir()
			s, err := newSandbox(dir)
			if err != nil {
				t.Fatal(err)
			}
			called := false
			s.fault = func(step string) error {
				if event == step && !called {
					called = true
					return errors.New("simulated lost response")
				}
				return nil
			}
			err = s.advance()
			if !called {
				t.Fatal("fault missed", err)
			}
			if (event == "backup" || event == "before-activate") != (err != nil) {
				t.Fatal("unexpected resolution", err)
			}
			if err != nil {
				if s.state.Channels.find("DezirClip-MyGo-preview-amd64.AppImage.zsync").ID == 0 {
					t.Fatal("failed to restore old channel")
				}
			}
			s, err = loadSandbox(dir)
			if err != nil {
				t.Fatal(err)
			}
			if err = s.advance(); err != nil {
				t.Fatal(err)
			}
			num := s.state.Next
			if err = s.advance(); err != nil || s.state.Next != num {
				t.Fatal("not idempotent", err)
			}
		})
	}
}
func TestRejectPartialInputs(t *testing.T) {
	for _, change := range []string{"missing", "changed", "foreign-stage", "same-version", "downgrade", "double-file"} {
		t.Run(change, func(t *testing.T) {
			s, e := newSandbox(t.TempDir())
			if e != nil {
				t.Fatal(e)
			}
			p, _ := plan(s.state.Product.Tag, strings.Repeat("b", 40), false)
			f := filepath.Join(s.dir, p.files()[0])
			switch change {
			case "missing":
				e = os.Remove(f)
			case "changed":
				e = os.WriteFile(f, []byte("changed"), 0600)
			case "foreign-stage":
				e = s.upload(2, "native-preview-pending-wrong.json", []byte("foreign"))
			case "double-file":
				e = s.upload(1, p.files()[0], []byte("other"))
			default:
				if change == "downgrade" {
					e = s.advance()
					if e != nil {
						t.Fatal(e)
					}
					old, _ := simulatedChannels("v0.4.0-rc.4")
					if e = old[0].apply(s, 2); e == nil {
						t.Fatal("accepted downgrade")
					}
					return
				}
				if e = s.advance(); e != nil {
					t.Fatal(e)
				}
				v, _ := simulatedChannels(p.Tag)
				v[0].Data = append(v[0].Data, 'a')
				if e = v[0].apply(s, 2); e == nil {
					t.Fatal("accepted conflicting version")
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			if e = s.advance(); e == nil || !s.state.Product.Draft {
				t.Fatal("invalid input was published", e)
			}
		})
	}
}
