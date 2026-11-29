package native

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

// EntryEditor owns one draft and its lifetime. Workers apply results through
// the owner on the UI thread, after the owner verifies this editor is current.
type EntryEditor struct {
	ctx                          context.Context
	cancel                       context.CancelFunc
	state                        protocol.LibraryStateParams
	id, timestamp                int64
	kind, content, tag           string
	edit                         application.EntryEdit
	feedback                     editorFeedback
	open, loading, failed, focus bool
	protected, confirmed         bool
}

type editorFeedback uint8

const (
	editorNoFeedback editorFeedback = iota
	editorLoadFailed
	editorTooLarge
	editorConflict
	editorSaveFailed
)

func NewEntryEditor(session context.Context, state protocol.RuntimeState, tag string) *EntryEditor {
	ctx, cancel := context.WithCancel(session)
	return &EntryEditor{
		ctx: ctx, cancel: cancel, kind: "text", tag: tag, open: true, focus: true,
		state: protocol.LibraryStateParams{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch},
	}
}

func NewHistoryEditor(session context.Context, state protocol.RuntimeState, entry protocol.DesktopEntry, protected bool) *EntryEditor {
	e := NewEntryEditor(session, state, "")
	e.id, e.timestamp, e.kind, e.protected = entry.Id, entry.Timestamp, entry.ContentType, protected
	e.loading, e.focus = true, false
	return e
}

func (e *EntryEditor) Protected() bool { return e.protected }

func (e *EntryEditor) Load(reader application.LibraryReader, post func(func())) {
	target := protocol.DesktopEntryParams{
		Id: e.id, ServiceInstanceId: e.state.ServiceInstanceId, ExpectedEpoch: e.state.ExpectedEpoch, Reveal: e.protected,
	}
	timestamp, kind := e.timestamp, e.kind
	go func() {
		ctx, cancel := context.WithTimeout(e.ctx, 5*time.Second)
		defer cancel()
		content, edit, err := reader.LoadEntryEdit(ctx, target, timestamp, kind)
		post(func() {
			if e.ctx.Err() != nil {
				return
			}
			e.loading = false
			if err != nil {
				e.failed, e.feedback = true, editorLoadFailed
				if errors.Is(err, application.ErrEntryTextTooLarge) {
					e.feedback = editorTooLarge
				}
				return
			}
			e.content, e.edit, e.focus = content, edit, true
		})
	}()
}

func (e *EntryEditor) canSave(private bool) bool {
	return e.open && e.ctx.Err() == nil && !e.failed && !e.loading &&
		strings.TrimSpace(e.content) != "" && (!private || e.confirmed)
}

// Save starts one mutation. Its result returns true on the UI thread when
// the owner should close this editor.
func (e *EntryEditor) Save(reader application.LibraryReader, private bool, post func(func() bool)) bool {
	if !e.canSave(private) {
		return false
	}
	if !application.EntryTextFits(e.content, e.id != 0) {
		e.feedback = editorTooLarge
		return false
	}
	e.feedback = editorNoFeedback
	id, kind, content, tag := e.id, e.kind, e.content, e.tag
	state, edit, confirmed := e.state, e.edit, private && e.confirmed
	go func() {
		ctx, cancel := context.WithTimeout(e.ctx, 6*time.Second)
		defer cancel()
		var err error
		if id == 0 {
			err = reader.AddEntryText(ctx, state, kind, content, tag, confirmed)
		} else {
			err = reader.SaveEntryEdit(ctx, edit, content, confirmed)
		}
		post(func() bool {
			if e.ctx.Err() != nil {
				return false
			}
			if err == nil {
				return true
			}
			var remote *client.RemoteError
			if errors.As(err, &remote) && remote.Code == protocol.WireErrorCodeHistoryRevisionChanged {
				e.feedback = editorConflict
			} else {
				e.feedback = editorSaveFailed
			}
			return false
		})
	}()
	return true
}

func (e *EntryEditor) View(c *ui.Context, kit uikit.Kit, text func(string, ...string) string, private, busy bool, save func()) bool {
	title := text("add_item")
	if e.id != 0 {
		title = text("edit_item")
	} else if e.tag != "" {
		title = text("add_item", "Add tagged entry")
	}
	kit.Dialog(c, &e.open, title, text("common_close"), busy, func() {
		_, height := c.Size()
		ui.Scroll(c).FillWidth().MaxHeight(max(72, height-130)).Children(func() {
			ui.Column(c).FillWidth().Gap(7).Children(func() {
				if e.loading {
					ui.Text(c, text("common_loading"))
				} else if !e.failed {
					e.fields(c, kit, text, private, busy)
				}
				message := ""
				switch e.feedback {
				case editorLoadFailed:
					message = text("native_editor_load_failed")
				case editorTooLarge:
					message = text("native_editor_too_large")
				case editorConflict:
					message = text("native_editor_conflict")
				case editorSaveFailed:
					message = text("native_editor_save_failed")
				}
				if message != "" {
					ui.Text(c, message).TextColor(c.Theme().Danger).Wrap()
				}
			})
		})
		ui.Row(c).Gap(6).Wrap().Justify(ui.End).Children(func() {
			if kit.Button(c, uikit.ButtonOptions{Label: text("common_cancel"), Disabled: busy}).Clicked() {
				e.open = false
			}
			if kit.Button(c, uikit.ButtonOptions{Label: text("common_save"), Disabled: busy || !e.canSave(private)}).Clicked() {
				save()
			}
		})
	})
	return e.open
}

func (e *EntryEditor) fields(c *ui.Context, kit uikit.Kit, text func(string, ...string) string, private, busy bool) {
	if e.id == 0 {
		kit.Select(c, &e.kind, text("native_entry_type"), []uikit.SelectOption{
			{Value: "text", Label: text("type_text")},
			{Value: "code", Label: text("type_code")},
		}, busy)
	}
	field := kit.TextArea(c, &e.content, "").FillWidth().Height(126).
		Label(text("native_entry_text")).Placeholder(text("input_content_placeholder")).ReadOnly(busy)
	if e.focus {
		field.Focus()
		e.focus = false
	}
	if private {
		label, hint := text("privacy_manual_confirm"), text("privacy_manual_hint")
		if e.id != 0 {
			label, hint = text("privacy_manual_edit_confirm"), text("privacy_manual_edit_hint")
		}
		kit.Checkbox(c, &e.confirmed, label).Disabled(busy)
		ui.Text(c, hint).TextColor(c.Theme().TextMuted).Wrap()
	}
}

func (e *EntryEditor) Close() {
	e.cancel()
	e.open, e.confirmed = false, false
	e.content, e.edit = "", application.EntryEdit{}
}
