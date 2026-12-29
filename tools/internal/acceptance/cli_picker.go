package acceptance

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const widgetPayload = "中文🙂 DZC_NATIVE_LITERAL\r\n$(not-a-command)\r\n\n"

func (c *cliCheck) fakePicker() string {
	tmp := c.p.dir
	fake := filepath.Join(tmp, suffix("fake"))
	c.step("compile synthetic picker", c.s.unit("", "rustc", "--edition=2021", "tests/fixtures/picker.rs", "-o", fake))
	if c.first != nil {
		return ""
	}
	c.p.env = append(c.p.env, "PATH="+tmp+string(os.PathListSeparator)+os.Getenv("PATH"),
		"DZC_FAKE_ARGUMENTS="+filepath.Join(tmp, "arguments.bin"), "DZC_FAKE_INPUT="+filepath.Join(tmp, "rows.txt"), "DZC_FAKE_ENV="+filepath.Join(tmp, "picked.env"))
	return fake
}
func cliPicker(c *cliCheck) {
	tmp := c.p.dir
	for _, name := range strings.Fields("bash zsh fish pwsh nu") {
		script := c.call(name)
		c.check(strings.Contains(script, "DZC_BIN") && strings.Contains(script, "tui") && !strings.Contains(script, "__DZC_EXECUTABLE__") && !strings.Contains(strings.ToLower(script), "python"), name+" widget generation")
	}
	nu := filepath.Join(tmp, "autoload", "dzc.nu")
	c.call("nu", "--install", nu)
	c.check(c.read(nu) == c.call("nu"), "nu autoload differs")
	c.call("nu", "--install", nu)
	c.write(nu, "user configuration\n")
	c.run(nil, "", 1, c.exe, "nu", "--install", nu)
	if runtime.GOOS != "windows" {
		alias := filepath.Join(tmp, "link.nu")
		c.step("nu symlink", os.Symlink(nu, alias))
		c.run(nil, "", 1, c.exe, "nu", "--install", alias)
	}
	c.check(c.read(nu) == "user configuration\n", "nu replaced user file")
	for _, info := range []string{"", "0", "-1", "42; anything", "malformed", "9223372036854775808"} {
		c.check(c.run([]string{"ROFI_RETV=1", "ROFI_INFO=" + info}, "", 1, c.exe, "rofi", "42\t[text] valid row") == "", "Rofi trusted display text")
	}
	_, err := os.Stat(c.p.db)
	c.check(errors.Is(err, os.ErrNotExist), "widget or invalid callback opened database")
	c.db("init")
	fake := c.fakePicker()
	c.add(widgetPayload, "text")
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"fzf", []string{"--no-multi", "--delimiter=\t", "--with-nth=2..", "--prompt=clipboard> "}},
		{"dmenu", []string{"-i", "-p", "clipboard"}},
		{"rofi", []string{"-dmenu", "-i", "-p", "clipboard"}},
	} {
		if c.first != nil {
			return
		}
		c.step("picker path", copyOne(fake, filepath.Join(tmp, suffix(tc.name)), 0700))
		out := c.run([]string{"FZF_DEFAULT_OPTS=--bind enter:execute(untrusted)", "FZF_DEFAULT_OPTS_FILE=untrusted", "FZF_DEFAULT_COMMAND=untrusted"}, "", 0, c.exe, "pick", "--backend", tc.name, "--action", "insert")
		c.check(out == widgetPayload, "selection changed line endings or content")
		c.check(c.read(filepath.Join(tmp, "arguments.bin")) == strings.Join(tc.args, "\x00"), "unexpected picker arguments")
		input := c.read(filepath.Join(tmp, "rows.txt"))
		c.check(strings.Count(input, "\n") == 1 && strings.Count(input, "\t") == 1 && !strings.Contains(input, "\r"), "unsafe picker row")
		c.check(c.read(filepath.Join(tmp, "picked.env")) == "[]", "picker inherited user command defaults")
	}
	for _, mode := range strings.Fields("cancel error forged invalid huge") {
		c.check(c.run([]string{"DZC_FAKE_MODE=" + mode}, "", 1, c.exe, "pick", "--backend", "fzf", "--action", "print") == "", "picker returned partial or forged content")
	}
	first := c.add("needle older", "code")
	c.add("needle middle", "code")
	c.add("needle newer", "text")
	c.db("order")
	c.check(c.call("pick", "--backend", "fzf", "--query", "needle", "--kind", "code", "--limit", "1", "--offset", "1", "--action", "id") == first+"\n", "picker type not applied before offset")
}
