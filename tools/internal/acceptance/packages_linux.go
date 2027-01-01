package acceptance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/upgrade"
)

func init() { testPackages = linuxPackages; packageWorker = linuxChild }

const profileHelper = "/tools/profile_fixture"

var managers = map[string]string{"dpkg": ".deb", "rpm": ".rpm", "pacman": ".pkg.tar.zst"}

type transaction struct {
	Current, Old Packages
	Target       artifact.Target
	Host         map[string]string
}

func namespaces() (map[string]string, error) {
	result := map[string]string{}
	for _, name := range []string{"user", "net", "pid", "ipc", "mnt"} {
		value, err := os.Readlink("/proc/self/ns/" + name)
		if err != nil {
			return nil, err
		}
		result[name] = value
	}
	return result, nil
}

func linuxPackages(job *packageTest) error {
	names := []string{"dpkg", "rpm"}
	if job.target.CPU == "x86_64" {
		names = append(names, "pacman")
	}
	var failed []error
	for _, old := range job.previous {
		fmt.Fprintf(os.Stderr, "Verifying AppImage history from %s\n", old.Version)
		if e := job.isolate("ui-appimage", old); e != nil {
			failed = append(failed, fmt.Errorf("AppImage from %s: %w", old.Version, e))
		}
	}
	for _, name := range names {
		for _, old := range job.previous {
			fmt.Fprintf(os.Stderr, "Verifying %s %s -> %s with network disabled\n", name, old.Version, job.version)
			if e := job.isolate(name, old); e != nil {
				failed = append(failed, fmt.Errorf("%s from %s: %w", name, old.Version, e))
			}
		}
	}
	for _, name := range append(names, "appimage") {
		fmt.Fprintln(os.Stderr, "Verifying native launcher and rendered history:", name)
		if e := job.isolate("ui-"+name, Packages{}); e != nil {
			failed = append(failed, fmt.Errorf("%s desktop: %w", name, e))
		}
	}
	return errors.Join(failed...)
}
func (job *packageTest) isolate(name string, old Packages) error {
	tools, err := os.MkdirTemp("", "dzc-packages-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tools)
	host, err := namespaces()
	if err != nil {
		return err
	}
	spec := transaction{job.current, old, job.target, host}
	spec.Current.Dir = "/candidate"
	spec.Old.Dir = "/baseline"
	b, err := json.Marshal(spec)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(tools, "identity.json"), b, 0600); err != nil {
		return err
	}
	exe := filepath.Join(job.root, "dist", "dzc-dev")
	if !strings.HasPrefix(name, "ui-") {
		var legacy string
		if old.Version == upgrade.Dual && (name == "dpkg" || name == "rpm") {
			legacy = "033"
		}
		image := "dzc-upgrade-" + name + legacy + ":local"
		args := []string{"docker", "run", "--rm", "--network=none", "--security-opt=no-new-privileges", "--env", "LC_ALL=C",
			"-v", tools + ":/tools:ro", "-v", exe + ":/tools/check:ro", "-v", job.fixture + ":" + profileHelper + ":ro",
			"-v", job.current.Dir + ":/candidate:ro", "-v", old.Dir + ":/baseline:ro", image, "/tools/check", "guard", "run", "/tools/check", "package-sandbox", name}
		// Mount nested files only on existing paths under the read-only directory.
		for _, n := range []string{"check", "profile_fixture"} {
			if err = os.WriteFile(filepath.Join(tools, n), nil, 0600); err != nil {
				return err
			}
		}
		return job.invoke(job.root, nil, args...)
	}
	bsdtar, err := exec.LookPath("bsdtar")
	if err != nil {
		return err
	}
	args := []string{"bwrap", "--unshare-user", "--unshare-pid", "--unshare-net", "--unshare-ipc",
		"--die-with-parent", "--new-session", "--clearenv", "--dev", "/dev", "--proc", "/proc",
		"--tmpfs", "/tmp", "--tmpfs", "/run", "--ro-bind", "/usr", "/usr", "--ro-bind", "/etc", "/etc",
		"--symlink", "usr/bin", "/bin", "--symlink", "usr/sbin", "/sbin", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64",
		"--ro-bind", filepath.Join(tools, "identity.json"), "/tools/identity.json",
		"--ro-bind", job.current.Dir, "/candidate", "--ro-bind", exe, "/tools/check", "--ro-bind", bsdtar, "/tools/bsdtar",
		"--ro-bind", job.fixture, profileHelper, "--chdir", "/tmp", "--setenv", "PATH", "/tools:/usr/bin:/bin",
		"--setenv", "LC_ALL", "C.UTF-8", "--setenv", "HOME", "/tmp", "--setenv", "XDG_RUNTIME_DIR", "/tmp/runtime",
		"/tools/check", "guard", "run", "/bin/sh", "-ec", `mkdir -m700 "$XDG_RUNTIME_DIR"; exec xvfb-run -a -s "-screen 0 1280x900x24 -nolisten tcp" dbus-run-session -- /tools/check package-sandbox "$1"`, "worker", name}
	if old.Version != "" {
		args = slices.Insert(args, 1, "--ro-bind", old.Dir, "/baseline")
	}
	return job.invoke(job.root, nil, args...)
}

func linuxChild(name string) error {
	host, err := namespaces()
	if err != nil {
		return err
	}
	b, err := os.ReadFile("/tools/identity.json")
	if err != nil {
		return err
	}
	var tx transaction
	if err = json.Unmarshal(b, &tx); err != nil {
		return err
	}
	ui := strings.HasPrefix(name, "ui-")
	for key, v := range host {
		if key == "user" && !ui {
			continue
		}
		if tx.Host[key] == "" || v == tx.Host[key] {
			return fmt.Errorf("expected a private %s namespace", key)
		}
	}
	if tx.Current.Dir != "/candidate" || tx.Old.Dir != "/baseline" || !tx.Target.Native() {
		return errors.New("invalid sandbox inputs")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	p, err := scratch()
	if err != nil {
		return err
	}
	defer p.close()
	s := &suite{Context: ctx, root: "/tmp", version: tx.Current.Version}
	c := &cliCheck{s: s, p: p, helper: profileHelper}
	if ui {
		if !strings.HasPrefix(os.Getenv("DISPLAY"), ":") || os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
			return errors.New("private display missing")
		}
		for _, n := range []string{"DISPLAY", "XAUTHORITY", "DBUS_SESSION_BUS_ADDRESS"} {
			c.p.env = append(c.p.env, n+"="+os.Getenv(n))
		}
		c.p.env = append(c.p.env, "GTK_A11Y=atspi", "GDK_BACKEND=x11", "NO_AT_BRIDGE=0", "GIO_USE_VFS=local", "LIBGL_ALWAYS_SOFTWARE=1", "MYGO_GPU=0", "APPIMAGE_EXTRACT_AND_RUN=1")
		return tx.launch(c, strings.TrimPrefix(name, "ui-"))
	}
	if _, e := os.Stat("/.dockerenv"); e != nil || os.Geteuid() != 0 || managers[name] == "" {
		return errors.New("expected a disposable package-manager container")
	}
	return tx.install(c, name)
}

// Only original authenticated archives and local metadata are visible in
// the transaction. Do not resolve or download dependencies during the test.
func (tx transaction) install(c *cliCheck, name string) error {
	old, e := tx.Old.member(managers[name])
	if e != nil {
		return e
	}
	current, e := tx.Current.member(managers[name])
	if e != nil {
		return e
	}
	pkg := "dezir-clip-my-go"
	if name == "pacman" {
		pkg = "dezirclip-mygo-bin"
	}
	add := map[string][]string{"dpkg": {"dpkg", "--install"}, "rpm": {"rpm", "--upgrade"}, "pacman": {"pacman", "-U", "--noconfirm", "--"}}[name]
	remove := map[string][]string{"dpkg": {"dpkg", "--purge"}, "rpm": {"rpm", "--erase"}, "pacman": {"pacman", "-R", "--noconfirm", "--"}}[name]
	query := map[string][]string{"dpkg": {"dpkg-query", "-W", "-f", "$" + "{Package} $" + `{Version} \n`}, "rpm": {"rpm", "-qa", "--qf", `%{NAME} %{VERSION}-%{RELEASE}\n`}, "pacman": {"pacman", "-Q"}}[name]
	verify := map[string][]string{"dpkg": {"dpkg", "--verify"}, "rpm": {"rpm", "-V"}, "pacman": {"pacman", "-Qkk"}}[name]
	getVersion := func() string {
		for line := range strings.SplitSeq(c.run(nil, "", 0, query...), "\n") {
			if v, ok := strings.CutPrefix(line, pkg+" "); ok {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	version := func(p Packages, archive string) string {
		switch name {
		case "dpkg":
			return strings.Replace(p.Version, "-", "~", 1)
		case "rpm":
			base, pre, ok := strings.Cut(p.Version, "-")
			if ok {
				return base + "-0." + pre
			}
			return base + "-1"
		default:
			info := strings.Fields(c.run(nil, "", 0, "pacman", "-Qp", "--", archive))
			if len(info) != 2 || info[0] != pkg || filepath.Base(archive) != pkg+"-"+info[1]+"-x86_64.pkg.tar.zst" {
				c.check(false, "bad Arch package metadata")
				return ""
			}
			return info[1]
		}
	}
	before, after := version(tx.Old, old), version(tx.Current, current)
	if name == "pacman" {
		c.check(strings.TrimSpace(c.run(nil, "", 0, "vercmp", before, after)) == "-1", "invalid Arch upgrade order")
	}
	const bin = "/usr/lib/DezirClip-MyGo"
	const launcher = "/usr/bin/dezirclip-mygo"
	const entry = "/usr/share/applications/DezirClip-MyGo.desktop"
	absent := func() {
		c.check(getVersion() == "", "unexpected package registration")
		for _, n := range []string{launcher, entry, bin + "/dzc", bin + "/dzc-service", bin + "/dzc-desktop", bin + "/libdzc_native.so"} {
			_, e := os.Lstat(n)
			c.check(errors.Is(e, os.ErrNotExist), "unexpected file "+n)
		}
	}
	install := func(file, want string, p Packages, repair bool) map[string]string {
		args := slices.Clone(add)
		if name == "rpm" && repair {
			args = append(args, "--replacepkgs")
		}
		if c.first == nil {
			c.step("package install", c.s.invoke(c.p.dir, c.p.env, append(args, file)...))
		}
		got := getVersion()
		c.check(got == want, fmt.Sprintf("installed version got %q want %q", got, want))
		out := strings.TrimSpace(c.run(nil, "", 0, append(verify, pkg)...))
		if name == "pacman" {
			c.check(strings.HasSuffix(out, " total files, 0 altered files"), "invalid Arch integrity check")
		} else {
			c.check(out == "", "unexpected package verification output")
		}
		for _, n := range []string{launcher, entry} {
			st, e := os.Stat(n)
			c.check(e == nil && st.Mode().IsRegular(), "missing desktop file "+n)
		}
		return c.packageInfo(bin, launcher, p, tx.Target)
	}
	absent()
	install(old, before, tx.Old, false)
	c.beginUpgrade()
	hashes := install(current, after, tx.Current, false)
	c.afterUpgrade(tx.Old.Version)
	again := install(current, after, tx.Current, true)
	for k, v := range hashes {
		c.check(v == again[k], "reinstall changed "+k)
	}
	c.retained(true)
	if c.first == nil {
		c.step("uninstall", c.s.invoke(c.p.dir, c.p.env, append(remove, pkg)...))
	}
	absent()
	c.retained(false)
	return c.first
}
