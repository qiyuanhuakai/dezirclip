package release

import (
	"context"
	"os"
	"testing"
)

func TestReadPublicChannels(t *testing.T) {
	if os.Getenv("DZC_AUDIT_044") != "1" {
		t.Skip("requires GitHub")
	}
	a := newGithub(context.Background(), false)
	r, e := a.read(418413063, channelTag)
	if e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"native-stable.json", "native-preview.json", "DezirClip-MyGo-preview-amd64.AppImage.zsync", "DezirClip-MyGo-preview-aarch64.AppImage.zsync"} {
		v := r.find(name)
		b, e := a.download(v)
		if e != nil {
			t.Fatal(e)
		}
		tr := newTransition(name, b, "v0.5.0-rc.1", "trial")
		tag, e := tr.parse(b)
		if e != nil {
			t.Error(name, e)
			continue
		}
		t.Log(name, tag)
		tr.Tag = tag
		if e = tr.apply(a, r.ID); e != nil {
			t.Fatal(e)
		}
	}
}
