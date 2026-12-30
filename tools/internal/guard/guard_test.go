package guard

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	if Trap() {
		os.Exit(125)
	}
	os.Exit(m.Run())
}

func TestGuardDetectsIgnoredChildFailure(t *testing.T) {
	if os.Getenv("DZC_GUARD_TEST_CHILD") == "1" {
		command := exec.Command(programs[1], "--version")
		if filepath.Base(filepath.Dir(command.Path)) != "bin" ||
			!strings.HasPrefix(filepath.Base(filepath.Dir(filepath.Dir(command.Path))), "dzc-guard-") {
			t.Fatalf("missing sentinel: %s", command.Path)
		}
		// Simulate a build step which probes a runtime and swallows the error.
		_ = command.Run()
		return
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := os.Getenv("PATH")
	t.Setenv("DZC_GUARD_TEST_CHILD", "1")
	err = runGuarded([]string{self, "-test.run=^TestGuardDetectsIgnoredChildFailure$"})
	if err == nil || !strings.HasPrefix(err.Error(), "retired project runtime detected:") || !strings.HasSuffix(strings.TrimSpace(err.Error()), " "+programs[1]) {
		t.Fatalf("expected a successful child and a recorded runtime attempt, got %v", err)
	}
	if os.Getenv("PATH") != path {
		t.Fatal("guard changed parent PATH")
	}
}

func TestRuntimeAudit(t *testing.T) {
	for _, pair := range [][2]string{{"task.sh", "#!/usr/bin/python3"}, {"app.go", `exec.Command("C:\\Program Files\\node.exe", "task")`}, {"build.rs", `Command::new("python3")`}, {"cache.Dockerfile", "RUN pnpm install"}, {"task.yml", "shell: python"}, {"task.ps1", `& 'C:\bin\node.exe' task.mjs`}, {"job.yml", "uses: actions/setup-node@v4"}, {"tools/internal/standalone/smoke.go", `bytes.Contains(script, []byte("dzc-integrations.py")); exec.Command("python")`}} {
		if !forbidden(pair[0], pair[1]) {
			t.Errorf("ignored %v", pair)
		}
	}
	for _, file := range []string{"test/setup.py", "tests/x.mjs", "package.json", "other/pnpm-lock.yaml", "build/x.pyc", "src/x.ts"} {
		if !removed.MatchString(file) {
			t.Errorf("permitted %s", file)
		}
	}
	if forbidden("logic.rs", "for node in window.nodes() {") {
		t.Fatal("identifier is not an execution")
	}
}
