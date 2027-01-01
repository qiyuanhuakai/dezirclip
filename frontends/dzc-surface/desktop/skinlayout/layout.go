// Package skinlayout resolves validated product slots. No user-provided
// identifier is ever looked up as a command or a component constructor.
package skinlayout

import (
	"github.com/MoeForge/moego/json"
	"fmt"
)

const Setting = "app.theme_layout"
const Standard = "standard"
const MaxColumns = 6

type Layout struct {
	Breakpoint   int
	Wide, Narrow Branch
	QuickPaste   *Quick
	Window       *Shape
}

type Shape struct {
	Kind     string
	Radius   float32
	Commands [][]any
}

type Branch struct {
	Side                         bool
	Last                         bool
	Activity                     bool
	Padding, Rail, Gap, MinWidth float32
	MaxColumns                   int
	Mode                         string
	Card                         []string
	Toolbar                      *Toolbar
	Settings                     *Settings
}
type Toolbar struct {
	Groups  [][]string
	Visible int
	Dense   bool
}
type Settings struct {
	Mode  string
	Order []string
}
type Quick struct {
	Mode                     string
	FullSectors, HalfSectors int
	Window                   *Shape
}

type node struct {
	Kind, ID, Mode, Overlay       string
	Padding, Width, MinWidth, Gap float32
	Columns                       int
	Child                         *node
	Children                      []*node
}

func Read(source *json.RawMessage) (*Layout, error) {
	if source == nil {
		return nil, nil
	}
	var layout Layout
	if err := json.Unmarshal(*source, &layout); err != nil {
		return nil, err
	}
	if layout.Breakpoint < 520 || layout.Breakpoint > 1600 {
		return nil, fmt.Errorf("invalid layout breakpoint")
	}
	return &layout, nil
}

func (b *Branch) UnmarshalJSON(data []byte) error {
	var src struct {
		Tree     *node
		Card     []string
		Toolbar  *Toolbar
		Settings *Settings
	}
	if err := json.Unmarshal(data, &src); err != nil {
		return err
	}
	*b = Branch{Card: src.Card, Toolbar: src.Toolbar, Settings: src.Settings, MaxColumns: 1}
	n := src.Tree
	for depth := 0; n != nil && depth < 4; depth++ {
		switch n.Kind {
		case "container":
			b.Padding += n.Padding
		case "stack":
			b.Activity = n.Overlay == "activity"
		default:
			if len(n.Children) != 2 || n.Children[0] == nil || n.Children[1] == nil || n.Kind != "row" && n.Kind != "column" {
				return fmt.Errorf("expected two layout slots")
			}
			b.Side = n.Kind == "row"
			if b.Side {
				b.Rail = n.Width
			}
			nav, history := n.Children[0], n.Children[1]
			if nav.ID != "navigation" {
				b.Last = true
				nav, history = history, nav
			}
			if history.Kind == "grid" {
				b.MaxColumns, b.MinWidth, b.Gap = history.Columns, history.MinWidth, history.Gap
				history = history.Child
			}
			if nav.ID != "navigation" || history == nil || history.ID != "history" || b.MaxColumns < 1 || b.MaxColumns > MaxColumns || b.Padding > 24 {
				return fmt.Errorf("missing or invalid layout slot")
			}
			b.Mode = history.Mode
			return nil
		}
		n = n.Child
	}
	return fmt.Errorf("incomplete layout")
}

// Window sizes are DIPs. The standard layout always remains a valid
// fallback, even if a compositor supplies a transient zero-sized frame.
func (l *Layout) At(width float32) *Branch {
	if l == nil {
		return nil
	}
	b := &l.Narrow
	if width >= float32(l.Breakpoint) {
		b = &l.Wide
	}
	if b.ContentWidth(width) < max(240, b.MinWidth) {
		return nil
	}
	return b
}

func (b *Branch) ContentWidth(width float32) float32 {
	if b == nil {
		return width
	}
	return width - b.Rail - 2*b.Padding
}
func (b *Branch) Columns(width float32) int {
	if b == nil || b.MaxColumns <= 1 || b.MinWidth < 1 {
		return 1
	}
	return max(1, min(b.MaxColumns, int((b.ContentWidth(width)+b.Gap)/(b.MinWidth+b.Gap))))
}
func (b *Branch) SettingsMode(width float32, threshold float32) string {
	if b != nil && b.Settings != nil {
		if b.Settings.Mode == "columns" && width < 640 || b.Settings.Mode == "rail" && width < threshold {
			return "single"
		}
		return b.Settings.Mode
	}
	if width >= threshold {
		return "rail"
	}
	return "single"
}
func (b *Branch) Compact(explicit string) bool {
	if explicit == "true" || explicit == "false" {
		return explicit == "true"
	}
	return b != nil && b.Mode == "compact"
}
func (b *Branch) Span(count int, width float32) (rows int, columns int) {
	columns = b.Columns(width)
	rows = (count + columns - 1) / columns
	return
}
