//go:build history_canvas

package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/historyhost"
)

type launcher struct {
	owner   *client.Client
	entries historyhost.Entries
	read    history.ReadPage
	window  *mygo.Window
	active  *canvas
	held    func() history.ReadOutcome
	message string
}

type canvas struct {
	app          *launcher
	window       *mygo.Window
	stream       *historyhost.EventStream
	presentation context.Context
	retire       context.CancelFunc
	history      history.Controller
	query        string
	notice       string
}

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	owner, err := client.OpenDesktop(ctx, os.Getenv("DZC_HISTORY_FIXTURE_VERSION"), false)
	if err != nil {
		log.Fatal(err)
	}
	defer owner.Close()
	app := &launcher{owner: owner, entries: historyhost.NewEntries(owner), read: historyhost.NewReader(owner)}
	mygo.App.WhenReady(func() {
		app.window = mygo.NewWindow(mygo.WindowOptions{
			Title: "History fixture launcher", X: 20, Y: 40, Width: 295, Height: 200, Content: ui.View(app.draw),
		})
		app.window.OnClosed(mygo.App.Quit)
		app.open()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func (a *launcher) draw(c *ui.Context) {
	ui.Column(c).Fill().Padding(12).Gap(9).Children(func() {
		if ui.Button(c, "Open history").Disabled(a.active != nil).Clicked() {
			a.open()
		}
		if ui.Button(c, "Deliver retired read").Disabled(a.active == nil || a.held == nil).Clicked() {
			deliver := a.held
			a.held = nil
			if deliver() == history.ReadSuperseded {
				a.message = "Retired read rejected"
			} else {
				a.message = "Retired read was applied"
			}
		}
		ui.Text(c, a.message)
		if ui.Button(c, "Exit fixture").Clicked() {
			mygo.App.Quit()
		}
	})
}

func (a *launcher) open() {
	page := &canvas{app: a, stream: historyhost.NewEventStream(a.owner.DesktopConnection, nil, nil)}
	a.active = page
	page.window = mygo.NewWindow(mygo.WindowOptions{
		Title: "Self-drawn history fixture", X: 330, Y: 55, Width: 660, Height: 465, Content: ui.View(page.draw),
	})
	page.window.OnClosed(func() {
		page.retire()
		page.history.Retire()
		a.active = nil
		a.window.Invalidate()
		go page.stream.Close()
	})
	page.authorize()
}

func (p *canvas) post(presentation context.Context, apply func()) {
	mygo.RunOnMain(func() {
		if presentation.Err() == nil && p.presentation == presentation {
			apply()
			p.window.Invalidate()
		}
	})
}

func (p *canvas) authorize() {
	if p.retire != nil {
		p.retire()
	}
	p.history.Retire()
	p.history.StartLoading()
	p.notice = ""
	presentation, cancel := context.WithCancel(context.Background())
	p.presentation, p.retire = presentation, cancel
	go func() {
		ctx, stop := context.WithTimeout(presentation, 4*time.Second)
		defer stop()
		state, err := p.app.entries.State(ctx)
		p.post(presentation, func() {
			if err != nil {
				p.history.Retire()
				p.notice = "Could not authorize history"
				return
			}
			p.history.Reset(state, history.Filter{Query: strings.TrimSpace(p.query)})
			p.load(false)
			go p.observe(presentation, state.EventSequence)
		})
	}()
}

func (p *canvas) observe(presentation context.Context, cursor uint64) {
	err := historyhost.Watch(presentation, cursor, p.stream.Read, func(events protocol.EventsResult) {
		p.post(presentation, func() {
			update := p.history.ApplyEvents(events)
			switch {
			case update.SessionChanged:
				p.authorize()
			case update.HistoryChanged && p.history.RefreshAfterEvent(false):
				p.load(false)
			}
		})
	})
	if err != nil {
		p.post(presentation, func() {
			p.history.Retire()
			p.notice = "History connection unavailable"
		})
	}
}

func (p *canvas) load(hold bool) {
	presentation := p.presentation
	ctx, request, active := p.history.BeginRead(presentation, false)
	if !active {
		return
	}
	p.notice = ""
	go func() {
		page, err := history.ReadRange(ctx, request, p.app.read)
		p.post(presentation, func() {
			if hold && err == nil {
				p.app.held = func() history.ReadOutcome {
					return p.history.Finish(request, page, nil, false)
				}
				p.notice = "Read held for delivery"
				p.app.window.Invalidate()
				return
			}
			p.history.Finish(request, page, err, false)
		})
	}()
}

func (p *canvas) edit(composing bool) {
	query := strings.TrimSpace(p.query)
	switch p.history.ChangeFilter(history.Filter{Query: query}, p.query, composing, false) {
	case history.FilterReadNow:
		p.load(false)
	case history.FilterDebounce:
		presentation := p.presentation
		p.history.DebounceSearch(func(fn func()) { p.post(presentation, fn) }, func() { p.load(false) })
	}
}

func (p *canvas) act(action history.RowAction) {
	ref := p.history.Reference(p.history.SelectedID(), p.history.Generation())
	request, active := p.history.BeginAction(ref, action, history.ActionOptions{})
	if !active {
		return
	}
	presentation := p.presentation
	go func() {
		outcome, err := history.ExecuteAction(presentation, request, p.app.entries.Ports())
		p.post(presentation, func() {
			if !p.history.EndAction(request) {
				return
			}
			switch {
			case err != nil:
				p.notice = "History action failed"
			case outcome == history.ActionCopied:
				p.notice = "Entry copied"
			default:
				p.notice = "Entry updated"
			}
		})
	}()
}

func (p *canvas) draw(c *ui.Context) {
	ui.Column(c).Fill().Padding(14).Gap(7).Children(func() {
		field := ui.TextInput(c.Key("search"), &p.query).Label("Search history").FillWidth()
		p.edit(field.Composing())
		ui.Row(c).Gap(6).Children(func() {
			if ui.Button(c, "Load older entries").Disabled(!p.history.HasMore() || p.history.Reading()).Clicked() {
				p.load(false)
			}
			if ui.Button(c, "Last row").Disabled(p.history.Count() == 0).Clicked() {
				p.history.SelectIndex(p.history.Count() - 1)
			}
			if ui.Button(c, "Copy selected").Disabled(p.history.SelectedID() == 0).Clicked() {
				p.act(history.Copy)
			}
			if ui.Button(c, "Pin selected").Disabled(p.history.SelectedID() == 0).Clicked() {
				p.act(history.TogglePin)
			}
		})
		p.drawRows(c)
		ui.Text(c, p.status()).Label(p.status())
		ui.Row(c).Gap(6).Children(func() {
			if ui.Button(c, "Reload history").Clicked() {
				p.authorize()
			}
			if ui.Button(c, "Hold next read").Disabled(p.history.Reading() || p.history.Count() == 0 || p.app.held != nil).Clicked() {
				p.load(true)
			}
			if ui.Button(c, "Close history").Clicked() {
				p.window.Close()
			}
		})
	})
}

func (p *canvas) status() string {
	switch {
	case p.notice != "":
		return p.notice
	case p.history.Reading():
		return "Loading history"
	case p.history.Failed():
		return "Could not read history"
	case p.history.Count() == 0:
		return "No history entries"
	default:
		return fmt.Sprintf("Loaded %d entries", p.history.Count())
	}
}

func (p *canvas) drawRows(c *ui.Context) {
	const visible = 8
	first := max(0, p.history.SelectedIndex()-visible+1)
	ui.Column(c.Key("painted history")).FillWidth().Grow(1).Gap(3).Children(func() {
		for i := first; i < min(p.history.Count(), first+visible); i++ {
			row := p.history.Row(i)
			label := row.Preview
			if row.IsPinned {
				label = "Pinned · " + label
			}
			selected := i == p.history.SelectedIndex()
			element := ui.ButtonBase(c.Key(strconv.FormatInt(row.Id, 10))).Label(label).
				FillWidth().Height(30).Selected(selected).Draw(func(painter *ui.Painter, rect ui.Rect) {
				background, foreground := ui.RGB(227, 235, 244), ui.RGB(23, 42, 61)
				if selected {
					background, foreground = ui.RGB(42, 86, 145), ui.RGB(255, 255, 255)
				}
				painter.Fill(rect, background, 5)
				painter.Text(rect.X+12, rect.Y+7, label, 14, foreground)
			})
			if element.Clicked() {
				p.history.SelectIndex(i)
			}
		}
	})
}
