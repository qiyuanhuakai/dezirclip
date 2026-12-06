// Package defaultapps owns the default application catalog for one settings
// presentation. Its caller serializes updates on the presentation thread.
package defaultapps

import (
	"maps"
	"strings"
)

func Kinds() [6]string {
	return [6]string{"text", "rich_text", "image", "video", "code", "url"}
}

type Application struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type Choice struct {
	Value string
	Label string
}

type Row struct {
	Choices   []Choice
	SavedName string
}

type Phase uint8

const (
	Idle Phase = iota
	Loading
	Ready
	Failed
)

type Read struct {
	catalog *Catalog
}

type Result struct {
	Installed  []Application
	Defaults   map[string]string
	ScanFailed bool
}

type Catalog struct {
	phase   Phase
	read    *Read
	system  map[string]string
	labels  map[string]string
	choices []Choice
}

func (c *Catalog) Phase() Phase { return c.phase }

func (c *Catalog) Begin(retry bool) *Read {
	expected := Idle
	if retry {
		expected = Failed
	}
	if c.phase != expected {
		return nil
	}
	read := &Read{catalog: c}
	c.read, c.phase = read, Loading
	return read
}

// Complete accepts the current request. An error in one source still allows
// the other source and the previously loaded options to be shown.
func (c *Catalog) Complete(read *Read, result Result) bool {
	if read == nil || read != c.read || read.catalog != c {
		return false
	}
	c.read, c.phase = nil, Ready
	if !result.ScanFailed {
		c.labels, c.choices = choices(result.Installed)
	} else {
		c.phase = Failed
	}
	for _, kind := range Kinds() {
		if _, ok := result.Defaults[kind]; !ok {
			c.phase = Failed
		}
	}
	if c.system == nil {
		c.system = make(map[string]string, len(result.Defaults))
	}
	maps.Copy(c.system, result.Defaults)
	return true
}

func (c *Catalog) Retire() {
	if c.read != nil {
		c.read, c.phase = nil, Idle
	}
}

func (c *Catalog) Row(kind, selected, textOverride, systemLabel, followTextLabel string) Row {
	label, name := systemLabel, applicationName(c.system[kind])
	if kind == "code" && textOverride != "" {
		label, name = followTextLabel, c.labels[textOverride]
		if name == "" {
			name = applicationName(textOverride)
		}
	}
	if name != "" {
		label += " (" + name + ")"
	}
	row := Row{Choices: make([]Choice, 1, len(c.choices)+2), SavedName: applicationName(selected)}
	row.Choices[0] = Choice{Label: label}
	row.Choices = append(row.Choices, c.choices...)
	if _, exists := c.labels[selected]; selected != "" && !exists {
		row.Choices = append(row.Choices, Choice{Value: selected, Label: row.SavedName})
	}
	return row
}

func choices(apps []Application) (map[string]string, []Choice) {
	labels := make(map[string]string, len(apps))
	counts := make(map[string]int, len(apps))
	options := make([]Choice, 0, len(apps))
	for _, app := range apps {
		if _, exists := labels[app.Path]; app.Path == "" || exists {
			continue
		}
		name := app.Name
		if name == "" {
			name = applicationName(app.Path)
		}
		labels[app.Path] = name
		counts[strings.ToLower(name)]++
		options = append(options, Choice{Value: app.Path, Label: name})
	}
	for index := range options {
		option := &options[index]
		if counts[strings.ToLower(option.Label)] > 1 {
			option.Label += " (" + option.Value + ")"
		}
	}
	return labels, options
}

func applicationName(path string) string {
	name := path[strings.LastIndexAny(path, "/\\")+1:]
	if len(name) >= len(".exe") && strings.EqualFold(name[len(name)-len(".exe"):], ".exe") {
		return name[:len(name)-len(".exe")]
	}
	return name
}
