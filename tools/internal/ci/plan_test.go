package ci

import "testing"

func TestModesAndRequiredJobs(t *testing.T) {
	no := false
	for _, c := range []struct {
		event string
		r     request
		want  string
	}{
		{"pull_request", request{}, "development"}, {"push", request{Source: true}, "source-acceptance"},
		{"workflow_dispatch", request{Full: &no}, "development"}, {"workflow_dispatch", request{Mode: "auto"}, "full"},
		{"workflow_dispatch", request{Crash: true, Package: true}, ""}, {"workflow_dispatch", request{Mode: "full", Source: true}, ""},
		{"workflow_dispatch", request{Mode: "unknown"}, ""}, {"pull_request", request{Source: true}, ""}, {"push", request{Darwin: true}, ""},
	} {
		got, err := c.r.resolve(c.event)
		if got != c.want || (err != nil) != (c.want == "") {
			t.Errorf("%+v: %q, %v", c, got, err)
		}
	}
	for _, c := range []struct {
		mode      string
		desktop   int
		installer bool
	}{
		{"source-acceptance", 2, false}, {"development", 0, false}, {"full", 4, true}, {"mygo-package", 1, false}, {"native-file-drag", 2, false}, {"windows-service-startup", 1, false}, {"darwin-native", 0, false}, {"legacy-mygo-installer", 0, true},
	} {
		p := selectPlan(c.mode, false)
		if len(p.Targets) != c.desktop || p.Installer != c.installer {
			t.Error(p)
		}
	}
	if !selectPlan("development", true).Installer || !changed(t.TempDir(), "") {
		t.Fatal("missing diff cannot remove acceptance")
	}
	p := selectPlan("source-acceptance", true)
	jobs := map[string]outcome{"ci-desktop-plan": {"success"}, "contracts": {"success"}, "rust-development": {"success"}, "go-development": {"success"}, "desktop": {"success"}, "standalone-cli": {"skipped"}, "mygo-installer": {"skipped"}, "darwin-native": {"skipped"}}
	if err := p.check(jobs); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"skipped", "cancelled", "failure", ""} {
		jobs["desktop"] = outcome{status}
		if p.check(jobs) == nil {
			t.Fatal(status)
		}
	}
	delete(jobs, "desktop")
	if p.check(jobs) == nil {
		t.Fatal("missing job accepted")
	}
}
