package acceptance

import (
	"slices"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/upgrade"
)

func TestPredecessorsAreExact(t *testing.T) {
	for _, target := range []string{"0.5.0-rc.4", "0.5.0", "1.0.0-rc.1"} {
		var inputs []Packages
		for _, cp := range upgrade.For(target) {
			p := Packages{Version: cp.Version, Revision: cp.Revision}
			if cp.Schema == 2 {
				p.Module = "native"
				p.Desktop = "desktop"
			}
			inputs = append(inputs, p)
		}
		if !validPredecessors(target, inputs) {
			t.Fatal("complete inputs refused for", target)
		}
		if validPredecessors(target, inputs[1:]) || validPredecessors(target, append(slices.Clone(inputs), inputs[0])) {
			t.Fatal("partial or extra inputs allowed")
		}
		bad := slices.Clone(inputs)
		bad[0] = inputs[1]
		if validPredecessors(target, bad) {
			t.Fatal("duplicate checkpoint allowed")
		}
		for i := range inputs {
			bad = slices.Clone(inputs)
			bad[i].Revision = "foreign"
			if validPredecessors(target, bad) {
				t.Fatal("foreign revision allowed")
			}
			bad = slices.Clone(inputs)
			if bad[i].Module != "" {
				bad[i].Module = ""
			} else {
				bad[i].Module = "unexpected"
			}
			if validPredecessors(target, bad) {
				t.Fatal("module mismatch allowed")
			}
		}
	}
	if validPredecessors("unknown", nil) {
		t.Fatal("empty inputs allowed")
	}
}
