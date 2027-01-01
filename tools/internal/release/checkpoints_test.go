package release

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/upgrade"
)

func TestBaselineProjectionIsReadOnly(t *testing.T) {
	empty := t.TempDir()
	o := options{tag: "v1.0.0-rc.1"}
	got, err := o.baselineVersions(empty)
	if err != nil || !slices.Equal(got, upgrade.Versions("1.0.0-rc.1")) {
		t.Fatalf("offline projection %v: %v", got, err)
	}
	for _, tag := range []string{"1.0.0", "v1.0", "v1.0.0+x", "v1.0.0-other.1"} {
		if _, err := (options{tag: tag}).baselineVersions(empty); err == nil {
			t.Fatalf("accepted invalid projection %s", tag)
		}
	}
	o.dir, o.target = empty, "windows-x86_64"
	if _, err := o.baselineVersions(empty); err == nil {
		t.Fatal("a projection cannot authorize a download without a matching checkout")
	}
	o.tag = "v" + upgrade.PreModule
	if got, err := o.baselineVersions(empty); err != nil || !slices.Equal(got, []string{upgrade.Dual, upgrade.PreModule}) {
		t.Fatalf("legacy replay %v: %v", got, err)
	}
	o.target = "linux-x86_64"
	if _, err := o.baselineVersions(empty); err == nil {
		t.Fatal("Windows replay exception applied to Linux")
	}
}

func TestUpgradeCases(t *testing.T) {
	for _, v := range []string{"0.5.0-rc.4", "0.5.0", "1.0.0-rc.1"} {
		p, err := plan("v"+v, revision, false)
		if err != nil {
			t.Fatal(err)
		}
		want := upgrade.Versions(v)
		for _, target := range base {
			cases := p.runtimeCases(target)
			if len(cases) <= len(want) || !slices.Equal(cases[:len(want)], want) ||
				slices.Contains(cases, "arch") != (target == "linux-x86_64") {
				t.Fatalf("wrong runtime evidence %s: %v", target, cases)
			}
		}
	}
}

func TestV2Checkpoint(t *testing.T) {
	for _, version := range []string{"0.5.0-rc.4", "0.5.0"} {
		t.Run(version, func(t *testing.T) {
			cp, ok := upgrade.Lookup(version)
			if !ok || cp.Schema != 2 || cp.Database != 25 {
				t.Fatal("missing v2 format 25 checkpoint")
			}
			testV2Checkpoint(t, cp)
		})
	}
}

func testV2Checkpoint(t *testing.T, cp upgrade.Checkpoint) {
	p, e := plan(cp.Tag(), cp.Revision, false)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Unix(1000, 0).UTC()
	digest := strings.Repeat("b", 64)
	c := candidate{Schema: 2, Policy: "native-desktop-arch-v2", Repo: repository, Tag: p.Tag, Source: p.Source, ReleaseID: 2,
		Run: origin{42, 73, 2}, Cutoffs: map[string]time.Time{uploadJob: now}, Channel: channel{p.Channel, p.Channel + ".json", digest}}
	for i, f := range p.files() {
		c.Products = append(c.Products, asset{ID: int64(i + 1), Name: f, Size: 1, State: "uploaded", Digest: "sha256:" + digest, Created: now, Updated: now})
	}
	for i, r := range append(p.roles(), role{uploadCheck, ""}) {
		n := 1
		if r.kind == uploadCheck {
			n = 2
		}
		c.Inputs = append(c.Inputs, input{Name: r.name(n), ID: int64(i + 1), JobID: int64(100 + i), Run: c.Run.ID, Attempt: n,
			Digest: "sha256:" + digest, Created: now, Size: 1, Report: !r.product()})
		if r.kind == desktop {
			target, _ := artifact.Parse(r.target)
			c.Builds = append(c.Builds, buildIdentity{p.version() + "@" + p.Source, target.Triple(), digest, digest, true})
		}
	}
	b, err := encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = pinned(b, cp); err == nil {
		t.Fatal("accepted unpinned data")
	}
	cp.SealSHA256 = artifact.Hash(b)
	if _, _, err = pinned(b, cp); err != nil {
		t.Fatal(err)
	}
	for name, corrupt := range map[string]func(*candidate){
		"source": func(c *candidate) { c.Source = revision },
		"schema": func(c *candidate) { c.Schema = 1 },
		"policy": func(c *candidate) { c.Policy = "native-desktop-arch-v1" },
		"channel mixup": func(c *candidate) {
			if p.preview() {
				c.Channel.Name = "native-stable"
			} else {
				c.Channel.Name = "native-preview"
			}
			c.Channel.Asset = c.Channel.Name + ".json"
		},
		"exception":          func(c *candidate) { c.Exception = &c.Run },
		"missing module":     func(c *candidate) { c.Builds[0].Module = "" },
		"duplicate target":   func(c *candidate) { c.Builds[1] = c.Builds[0] },
		"foreign input":      func(c *candidate) { c.Inputs[0].Run++ },
		"duplicate producer": func(c *candidate) { c.Inputs[1].JobID = c.Inputs[0].JobID },
		"future attempt":     func(c *candidate) { c.Inputs[1].Attempt = 3 },
		"missing file":       func(c *candidate) { c.Products = c.Products[1:] },
		"late asset":         func(c *candidate) { c.Products[0].Updated = now.Add(time.Second) },
	} {
		t.Run(name, func(t *testing.T) {
			var altered candidate
			if e := decode(b, &altered); e != nil {
				t.Fatal(e)
			}
			corrupt(&altered)
			other, e := encode(altered)
			if e != nil {
				t.Fatal(e)
			}
			pin := cp
			pin.SealSHA256 = artifact.Hash(other)
			if _, _, e = pinned(other, pin); e == nil {
				t.Fatal("accepted invalid seal even with corresponding digest")
			}
		})
	}
}
