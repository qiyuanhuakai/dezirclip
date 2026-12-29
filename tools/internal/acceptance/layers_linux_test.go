package acceptance

import (
	"image"
	"io"
	"testing"
)

func TestPrivateSurfaceTraceUsesCommittedStateAndDiscardsRetiredIDs(t *testing.T) {
	for _, prefix := range []string{"@", "#"} {
		var trace layerTrace
		send := func(s string) {
			for _, r := range s + "\n" {
				if r == '@' {
					r = rune(prefix[0])
				}
				io.WriteString(&trace, string(r))
			}
		}
		mapRole := func() {
			send(` -> zwlr_layer_shell_v1@20.get_layer_surface(new id zwlr_layer_surface_v1@3, wl_surface@4, nil, 2, "DezirClip MyGo")`)
			send("zwlr_layer_surface_v1@3.set_anchor(5)")
			send("zwlr_layer_surface_v1@3.set_margin(5, 0, 0, 7)")
			send("zwlr_layer_surface_v1@3.configure(7, 310, 440)")
			send("wl_surface@4.attach(wl_buffer@14, 0, 0)")
			if len(trace.mapped()) != 0 {
				t.Fatal("uncommitted attach")
			}
			send("wl_surface@4.commit()")
			if trace.single() != image.Rect(7, 5, 317, 445) {
				t.Fatal("wrong geometry", trace.mapped())
			}
		}
		mapRole()
		send("wl_surface@4.attach(nil, 0, 0)")
		if trace.single().Empty() {
			t.Fatal("uncommitted detach")
		}
		send("wl_surface@4.commit()")
		if len(trace.mapped()) != 0 {
			t.Fatal("hidden surface")
		}
		send("zwlr_layer_surface_v1@3.destroy()")
		mapRole()
		send("wl_surface@4.destroy()")
		if len(trace.mapped()) != 0 {
			t.Fatal("retired surface")
		}
	}
}
