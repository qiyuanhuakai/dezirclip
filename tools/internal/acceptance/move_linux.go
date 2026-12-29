package acceptance

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

func moveHistory(c *cliCheck) {
	p := &c.p
	original := filepath.Join(p.dir, "data", "io.github.qiyuanhuakai.dezirclip")
	target := filepath.Join(p.dir, "moved profile")
	next := filepath.Join(p.dir, "online move")
	redirect := filepath.Join(original, "datapath.txt")
	override := func(db string) []string { return []string{"DEZIRCLIP_DB_PATH=" + db} }
	p.env = slices.DeleteFunc(p.env, func(v string) bool {
		return strings.HasPrefix(v, "DEZIRCLIP_DB_PATH=") || strings.HasPrefix(v, "TIEZ_DB_PATH=")
	})
	c.step("moved profile", os.Mkdir(target, 0700))
	c.step("online profile", os.Mkdir(next, 0700))
	c.call("add", "installed-before-relocation")
	c.run(override(p.db), "", 1, c.exe, "service", "move-data", target)
	absent := func(path string) bool { _, err := os.Lstat(path); return errors.Is(err, os.ErrNotExist) }
	start := func(env []string) serviceReport {
		return c.status(c.run(env, "", 0, c.exe, "service", "start", "--no-capture", "--json"))
	}
	for _, env := range [][]string{nil, override(filepath.Join(target, "another.db"))} {
		start(env)
		c.run(nil, "", 1, c.exe, "service", "move-data", target)
		c.check(absent(redirect) && absent(filepath.Join(target, "clipboard.db")), "move while profile busy")
		c.step("stop", c.s.stopService(p.dir, c.exe, append(slices.Clone(p.env), env...)))
		if c.first != nil {
			return
		}
	}
	c.call("service", "move-data", target)
	c.check(c.read(redirect) == target && strings.Contains(c.call("get", "latest"), "installed-before-relocation"), "offline move lost data or redirect")
	c.call("add", "after-offline-move")
	c.check(strings.Contains(c.call("get", "latest"), "after-offline-move"), "relocated write")
	old := override(filepath.Join(original, "clipboard.db"))
	c.check(strings.Contains(c.run(old, "", 0, c.exe, "get", "latest"), "installed-before-relocation"), "source changed during relocation")
	if c.first != nil {
		return
	}
	first := start(nil)
	defer func() { c.step("stop after move", c.s.stopService(p.dir, c.exe, p.env)) }()
	read := func(env []string) serviceReport {
		return c.status(c.run(env, "", 0, c.exe, "service", "status", "--json"))
	}
	moved := override(filepath.Join(target, "clipboard.db"))
	c.check(first.State.ID == read(moved).State.ID, "moved service undiscoverable")
	c.run(old, "", 1, c.exe, "service", "status", "--json")
	move := func(instance string, epoch uint64, code int) {
		c.run(nil, "", code, c.exe, "service", "move-data", next, "--from-instance", instance, "--epoch", strconv.FormatUint(epoch, 10))
	}
	instance := first.State.ID
	move("different-instance", first.State.Epoch, 1)
	move(instance, first.State.Epoch+1, 1)
	c.call("privacy", "on")
	move(instance, read(nil).State.Epoch, 1)
	c.call("privacy", "off")
	epoch := read(nil).State.Epoch
	blocked := filepath.Join(target, "attachments", "fixture-link")
	c.step("attachment", os.MkdirAll(filepath.Dir(blocked), 0700))
	c.step("link", os.Symlink(p.dir, blocked))
	move(instance, epoch, 1)
	c.check(c.read(redirect) == target && absent(filepath.Join(next, "clipboard.db")) && read(nil).State.ID == instance, "failed migration replaced active host")
	c.call("add", "source-still-writable")
	c.step("unlink", os.Remove(blocked))
	move(instance, epoch, 0)
	c.check(read(nil).State.ID != instance && c.read(redirect) == next && strings.Contains(c.call("get", "latest"), "source-still-writable"), "online migration lost a write or owner")
	c.run(moved, "", 1, c.exe, "service", "status", "--json")
}
