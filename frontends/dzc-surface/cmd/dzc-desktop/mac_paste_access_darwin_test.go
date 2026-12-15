package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMacPasteWarningOpensClipboardSettings(t *testing.T) {
	for _, width := range []int{390, 810} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			n := &nativeMain{preferences: map[string]string{"app.language": "en"}}
			n.macPaste = macPasteState{afterUpdate: true}
			n.macPaste.observe([]string{"cmd", "direct", "special"}, nil)
			v := ui.NewTester(n.windowContent(), float32(width), 700)
			if err := v.Click(n.text("mac_paste_review")); err != nil {
				t.Fatal(err)
			}
			v.Frame()
			if !n.settingsPaneVisible("clipboard") || !v.HasText(n.text("mac_paste_repair")) || !v.HasText(n.text("mac_paste_missing_keyboard")) {
				t.Fatalf("update prompt did not open the permission controls: %+v", v.Texts())
			}
		})
	}
}

func TestMacPasteResetsOnlyOwnAppAfterConfirmation(t *testing.T) {
	var calls []string
	denied := errors.New("reset unavailable")
	run := func(_ context.Context, tool string, args ...string) error {
		calls = append(calls, tool+" "+strings.Join(args, " "))
		if len(calls) == 1 {
			return denied
		}
		return nil
	}
	if err := resetPasteGrants(t.Context(), run); !errors.Is(err, denied) {
		t.Fatalf("partial reset was treated as success: %v", err)
	}
	want := []string{
		"/usr/bin/tccutil reset PostEvent io.github.qiyuanhuakai.dezirclip.mygo",
		"/usr/bin/tccutil reset Accessibility io.github.qiyuanhuakai.dezirclip.mygo",
	}
	if !slices.Equal(calls, want) {
		t.Fatalf("unexpected reset scope: %v", calls)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := resetPasteGrants(ctx, run); !errors.Is(err, context.Canceled) || len(calls) != 2 {
		t.Fatal("cancelled recovery launched a permissions command")
	}
}
