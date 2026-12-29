package protocol

import (
	"fmt"
	"maps"
	"github.com/MoeForge/moego/regexp"
	"slices"
	"strconv"
	"strings"
)

const extraKeys = "desktopSnapshotExtraKeys"

var keyPattern = regexp.MustCompile(`^app\.[a-z][a-z0-9_]*$`)
var labelPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
var seedPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)

type setting struct {
	key, label, kind, seed string
	restart, hasSeed       bool
	values                 []string
	labels                 *node
	low, high              string
}

func readSetting(n *node) (setting, error) {
	s := setting{key: n.str("key"), label: n.str("labelKey"), kind: n.str("kind"), labels: n.get("optionLabelKeys")}
	if !keyPattern.MatchString(s.key) || !labelPattern.MatchString(s.label) || n.get("requiresRestart") == nil {
		return s, fmt.Errorf("invalid key, label or restart policy")
	}
	var ok bool
	if s.restart, ok = n.get("requiresRestart").val.(bool); !ok {
		return s, fmt.Errorf("invalid restart policy")
	}
	if v := n.get("seedDefault"); v != nil && v.val != nil {
		s.seed, s.hasSeed = v.val.(string)
		if !s.hasSeed {
			return s, fmt.Errorf("expected string seed")
		}
	}
	if v := n.get("values"); v != nil {
		var err error
		if s.values, err = v.strings(); err != nil {
			return s, err
		}
	}
	if (s.kind == "enum") != (len(s.values) > 0) {
		return s, fmt.Errorf("invalid choices")
	}
	switch s.kind {
	case "enum":
		if s.hasSeed && !slices.Contains(s.values, s.seed) {
			return s, fmt.Errorf("invalid enum default")
		}
	case "boolean":
		if s.hasSeed && s.seed != "true" && s.seed != "false" {
			return s, fmt.Errorf("invalid boolean default")
		}
	case "integer":
		if s.hasSeed && !seedPattern.MatchString(s.seed) {
			return s, fmt.Errorf("invalid integer default")
		}
	case "string":
	default:
		return s, fmt.Errorf("unsupported setting kind")
	}
	if n.get("minimum") != nil || n.get("maximum") != nil {
		lo, e := integer(n.get("minimum"))
		hi, d := integer(n.get("maximum"))
		if s.kind != "integer" || e != nil || d != nil || lo.Cmp(hi) > 0 || !lo.IsInt64() || !hi.IsInt64() || lo.Int64() < -1<<31 || hi.Int64() > 1<<31-1 {
			return s, fmt.Errorf("invalid integer range")
		}
		if v, e := strconv.ParseInt(s.seed, 10, 32); s.hasSeed && (e != nil || v < lo.Int64() || v > hi.Int64()) {
			return s, fmt.Errorf("default outside integer range")
		}
		s.low, s.high = lo.String(), hi.String()
	}
	if s.labels != nil {
		if s.labels.obj == nil || len(s.labels.keys) > 0 && len(s.labels.keys) != len(s.values) {
			return s, fmt.Errorf("invalid option labels")
		}
		for _, k := range s.labels.keys {
			if !slices.Contains(s.values, k) || !labelPattern.MatchString(s.labels.str(k)) {
				return s, fmt.Errorf("invalid option %s", k)
			}
		}
	}
	return s, nil
}

func quoted(values []string, sep string) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = strconv.Quote(v)
	}
	return strings.Join(parts, sep)
}

func (s setting) emit(group string, r, g *strings.Builder) {
	stem := strings.TrimPrefix(s.key, "app.")
	rn, gn := strings.ToUpper(stem), pascal(stem)
	var rlabels, glabels []string
	if s.labels != nil {
		for _, k := range s.labels.keys {
			rlabels = append(rlabels, fmt.Sprintf("(%q, %q)", k, s.labels.str(k)))
			glabels = append(glabels, fmt.Sprintf("%q: %q", k, s.labels.str(k)))
		}
	}
	fmt.Fprintf(r, "\npub const %s_KEY: &str = %q;\n", rn, s.key)
	fmt.Fprintf(g, "\nconst Setting%s = %q\nconst Setting%sLabel = %q\n", gn, s.key, gn, s.label)
	rsSeed, goSeed, seedExpr := "None", "nil", ""
	if s.hasSeed {
		rsSeed = "Some(" + strconv.Quote(s.seed) + ")"
		goSeed = "&seed"
		literal := s.seed
		seedExpr = strconv.Quote(s.seed)
		if s.kind == "enum" || s.kind == "string" {
			literal = seedExpr
			seedExpr = "Setting" + gn + "SeedDefault"
		}
		fmt.Fprintf(g, "const Setting%sSeedDefault = %s\n", gn, literal)
	}
	if s.low != "" {
		fmt.Fprintf(r, "pub const %s_RANGE: std::ops::RangeInclusive<i32> = %s..=%s;\n", rn, s.low, s.high)
		fmt.Fprintf(g, "const Setting%sMinimum = %s\nconst Setting%sMaximum = %s\n", gn, s.low, gn, s.high)
	}
	values := quoted(s.values, ", ")
	fmt.Fprintf(r, `pub const %s: Setting = Setting {
    key: %s_KEY,
    group: %q,
    kind: %q,
    values: &[%s],
    option_label_keys: &[%s],
    label_key: %q,
    requires_restart: %t,
    seed_default: %s,
};
`, rn, rn, group, s.kind, values, strings.Join(rlabels, ", "), s.label, s.restart, rsSeed)
	fmt.Fprintf(g, "\nfunc %sSetting() Setting {\n", gn)
	if s.hasSeed {
		fmt.Fprintf(g, "\tseed := %s\n", seedExpr)
	}
	gv, gl := "nil", "nil"
	if len(s.values) > 0 {
		gv = "[]string{" + values + "}"
	}
	if len(glabels) > 0 {
		gl = "map[string]string{" + strings.Join(glabels, ", ") + "}"
	}
	fmt.Fprintf(g, `	return Setting{
		Key:             Setting%s,
		Group:           %q,
		Kind:            %q,
		Values:          %s,
		OptionLabelKeys: %s,
		LabelKey:        Setting%sLabel,
		RequiresRestart: %t,
		SeedDefault:     %s,
	}
}
`, gn, group, s.kind, gv, gl, gn, s.restart, goSeed)
}

func (c *contract) settingCode() (string, string, error) {
	var r, g strings.Builder
	r.WriteString(`// Generated by dzc-dev generate protocol; edit protocol/settings.catalog.json or protocol/schema.
#[derive(Debug, Clone, Copy)]
pub struct Setting {
    pub key: &'static str,
    pub group: &'static str,
    pub kind: &'static str,
    pub values: &'static [&'static str],
    pub option_label_keys: &'static [(&'static str, &'static str)],
    pub label_key: &'static str,
    pub requires_restart: bool,
    pub seed_default: Option<&'static str>,
}
`)
	g.WriteString(`// Code generated by dzc-dev generate protocol. Edit protocol/settings.catalog.json or protocol/schema.
package protocol

type Setting struct {
	Key             string
	Group           string
	Kind            string
	Values          []string
	OptionLabelKeys map[string]string
	LabelKey        string
	RequiresRestart bool
	SeedDefault     *string
}
`)
	seen := map[string]bool{}
	for _, group := range c.settings.keys {
		if group == extraKeys {
			continue
		}
		entries := c.settings.get(group)
		if entries.list == nil {
			return "", "", fmt.Errorf("invalid settings group %s", group)
		}
		for _, item := range entries.list {
			s, err := readSetting(item)
			if err != nil {
				return "", "", fmt.Errorf("%s.%s: %w", group, s.key, err)
			}
			if seen[s.key] {
				return "", "", fmt.Errorf("duplicate setting %s", s.key)
			}
			seen[s.key] = true
			s.emit(group, &r, &g)
		}
	}
	if err := c.routes(&r, &g); err != nil {
		return "", "", err
	}
	return r.String(), g.String(), nil
}

func (c *contract) routes(r, g *strings.Builder) error {
	rules := c.defs.get("Request", "allOf")
	if rules == nil {
		return fmt.Errorf("missing request routes")
	}
	seen := map[string]bool{}
	emit := func(name string, keys []string) {
		fmt.Fprintf(r, "\npub const %s: &[&str] = &[\n", name)
		for _, key := range keys {
			fmt.Fprintf(r, "    %q,\n", key)
		}
		r.WriteString("];\n")
	}
	g.WriteString("\n// DesktopSettingMethod identifies the Host method allowed to write key.\nfunc DesktopSettingMethod(key string) Method {\n\tswitch key {\n")
	for _, route := range []struct{ name, constant string }{
		{"ApplicationSelection", "APPLICATION_SETTING_KEYS"}, {"ViewSettingParams", "VIEW_SETTING_KEYS"}, {"CaptureSettingParams", "CAPTURE_SETTING_KEYS"}, {"QueueSettingParams", ""},
	} {
		method := ""
		for _, rule := range rules.list {
			if rule.get("then", "properties", "params", "$ref").text() != "#/$defs/"+route.name {
				continue
			}
			if method != "" {
				return fmt.Errorf("duplicate settings route %s", route.name)
			}
			method = rule.get("if", "properties", "method", "const").text()
			if method == "" {
				return fmt.Errorf("empty method for %s", route.name)
			}
		}
		keys, err := c.defs.get(route.name, "properties", "key", "enum").strings()
		if method == "" || err != nil || len(keys) == 0 {
			return fmt.Errorf("missing or invalid route %s", route.name)
		}
		for _, k := range keys {
			if seen[k] {
				return fmt.Errorf("duplicate route for %s", k)
			}
			seen[k] = true
		}
		slices.Sort(keys)
		if route.constant != "" {
			emit(route.constant, keys)
		}
		fmt.Fprintf(g, "\tcase %s:\n\t\treturn Method%s\n", quoted(keys, ",\n\t\t"), pascal(method))
	}
	g.WriteString("\tdefault:\n\t\treturn \"\"\n\t}\n}\n")
	extra, err := c.settings.get(extraKeys).strings()
	if err != nil {
		return fmt.Errorf("invalid snapshot keys: %w", err)
	}
	for _, k := range extra {
		if seen[k] || !keyPattern.MatchString(k) {
			return fmt.Errorf("invalid or duplicated snapshot key %s", k)
		}
		seen[k] = true
	}
	emit("DESKTOP_PREFERENCE_KEYS", slices.Sorted(maps.Keys(seen)))
	return nil
}
