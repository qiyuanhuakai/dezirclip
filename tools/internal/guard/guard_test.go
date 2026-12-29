package guard

import "testing"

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
