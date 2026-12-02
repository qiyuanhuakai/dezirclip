//go:build !history_canvas

package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/entryedit"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/historyhost"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/ocr"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/qrpreview"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/quickpaste"
)

func main() {
	if err := check(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Independent history consumer passed paging, event reflow, bound edits, QR preview, OCR, Quick Paste, and authorization for deletion")
}

func check() error {
	session, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	owner, err := client.OpenDesktop(session, os.Getenv("DZC_HISTORY_FIXTURE_VERSION"), false)
	if err != nil {
		return err
	}
	defer owner.Close()

	entries := historyhost.NewEntries(owner)
	read := historyhost.NewReader(owner)
	stream := historyhost.NewEventStream(owner.DesktopConnection, nil, nil)
	defer stream.Close()

	var view history.Controller
	view.Reset(owner.Hello().State, history.Filter{})
	pull := func() error {
		ctx, request, started := view.BeginRead(session, false)
		if !started {
			return errors.New("page did not start")
		}
		page, err := history.ReadRange(ctx, request, read)
		if outcome := view.Finish(request, page, err, false); outcome != history.ReadCommitted {
			return fmt.Errorf("page outcome %v: %v", outcome, err)
		}
		return nil
	}
	if err := pull(); err != nil {
		return err
	}
	if view.Count() != history.PageSize || !view.HasMore() {
		return errors.New("invalid first page")
	}
	if err := pull(); err != nil {
		return err
	}
	if view.Count() != history.PageSize+3 || view.HasMore() {
		return errors.New("invalid last page")
	}

	id := view.IDAt(5)
	view.SelectID(id)
	ref := view.Reference(id, view.Generation())
	cursor := view.State().EventSequence
	watch, retire := context.WithCancel(session)
	delivered, drained := make(chan protocol.EventsResult, 1), make(chan error, 1)
	go func() {
		drained <- historyhost.Watch(watch, cursor, stream.Read, func(result protocol.EventsResult) {
			select {
			case delivered <- result:
			case <-watch.Done():
			}
		})
	}()
	defer func() {
		retire()
		<-drained
	}()

	ports := entries.Ports()
	ports.VerifyDeletion = entries.Verify
	act := func(ref history.EntryRef, action history.RowAction, options history.ActionOptions) error {
		request, ready := view.BeginAction(ref, action, options)
		if !ready {
			return errors.New("action was rejected")
		}
		_, err := history.ExecuteAction(session, request, ports)
		view.EndAction(request)
		return err
	}
	if err := act(ref, history.TogglePin, history.ActionOptions{}); err != nil {
		return err
	}
	select {
	case result := <-delivered:
		update := view.ApplyEvents(result)
		if !update.HistoryChanged || !update.RetainedRange || view.IsCurrent(ref) {
			return fmt.Errorf("unexpected pin update: %+v", update)
		}
	case <-session.Done():
		return errors.New("no real Host event arrived")
	}
	if err := pull(); err != nil {
		return err
	}
	if view.SelectedID() != id || !view.Row(view.SelectedIndex()).IsPinned {
		return errors.New("pin refresh lost the selection or pin")
	}

	ref = view.Reference(id, view.Generation())
	deletion, ready := view.BeginAction(ref, history.Delete, history.ActionOptions{ConfirmedDelete: true})
	if !ready {
		return errors.New("delete did not bind the original confirmation")
	}
	cli := filepath.Join(".", "dzc")
	if strings.HasSuffix(strings.ToLower(os.Args[0]), ".exe") {
		cli += ".exe"
	}
	cli, err = filepath.Abs(cli)
	if err != nil {
		return err
	}
	if out, err := exec.CommandContext(session, cli, "privacy", "on", "--seconds", "60").CombinedOutput(); err != nil {
		return fmt.Errorf("activate fixture privacy: %w: %s", err, out)
	}
	_, err = history.ExecuteAction(session, deletion, ports)
	view.EndAction(deletion)
	if !errors.Is(err, history.ErrActionSuperseded) {
		return fmt.Errorf("old confirmation was not rejected: %v", err)
	}

	if out, err := exec.CommandContext(session, cli, "privacy", "off").CombinedOutput(); err != nil {
		return fmt.Errorf("restore fixture privacy: %w: %s", err, out)
	}
	state, err := entries.State(session)
	if err != nil {
		return err
	}
	view.Retire()
	view.Reset(state, history.Filter{})
	if err := pull(); err != nil {
		return err
	}
	if view.IsCurrent(ref) || view.Reference(id, view.Generation()).ID() == 0 {
		return errors.New("privacy reauthorization incorrectly retained the old reference or deleted its row")
	}
	fresh := view.Reference(id, view.Generation())
	if err := act(fresh, history.Delete, history.ActionOptions{ConfirmedDelete: true}); err != nil {
		return err
	}
	state, err = entries.State(session)
	if err != nil {
		return err
	}
	view.Reset(state, history.Filter{})
	if err := pull(); err != nil {
		return err
	}
	if err := pull(); err != nil {
		return err
	}
	if view.Count() != history.PageSize+2 || view.Reference(id, view.Generation()).ID() != 0 {
		return errors.New("fresh confirmed deletion did not remove exactly one row")
	}
	if err := checkEditors(session, view.State(), view.Row(0), historyhost.NewEditor(owner)); err != nil {
		return err
	}
	view.Reset(state, history.Filter{Query: "Standalone tagged draft"})
	if err := pull(); err != nil {
		return err
	}
	if row := view.Row(0); view.Count() != 1 || row.ContentType != "code" || !slices.Contains(row.Tags, "editor fixture") {
		return fmt.Errorf("manual editor lost its type or tag: %+v", row)
	}
	qr := qrpreview.New(session, protocol.DesktopEntryParams{
		Id: view.IDAt(0), ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch,
	})
	defer qr.Close()
	qrReady := make(chan func() bool, 1)
	qr.Load(historyhost.NewQRReader(owner), func(apply func() bool) { qrReady <- apply })
	select {
	case apply := <-qrReady:
		if !apply() {
			return errors.New("standalone controller could not show the authorized QR")
		}
	case <-session.Done():
		return session.Err()
	}
	preview := qr.State().Preview
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("Standalone tagged draft")))
	if preview.Summary != "Standalone tagged draft" || !strings.HasPrefix(preview.Image, "data:image/png;base64,") ||
		preview.ContentSha256 != digest {
		return errors.New("standalone QR did not resolve the original history content")
	}
	if err := checkOCR(session, owner, state, cli); err != nil {
		return err
	}
	return checkQuickPaste(session, owner, cli)
}

func checkQuickPaste(ctx context.Context, owner *client.Client, cli string) error {
	const text = "Standalone Quick Paste selection 3581"
	stateReader := historyhost.NewEntries(owner)
	previous, err := stateReader.State(ctx)
	if err != nil {
		return err
	}
	if output, err := exec.CommandContext(ctx, cli, "add", text).CombinedOutput(); err != nil {
		return fmt.Errorf("seed Quick Paste: %w: %s", err, output)
	}
	read := historyhost.NewQuickPasteReader(owner.DesktopConnection, true)
	var panel quickpaste.Controller
	defer panel.Clear()
	query := func(display string, state protocol.RuntimeState, expected quickpaste.ReadOutcome) error {
		panel.Show("standalone", display, state)
		panel.Edit(text, false)
		delivery := make(chan func(), 1)
		var got quickpaste.ReadOutcome
		if !panel.Query(0, read, func(fn func()) { delivery <- fn }, "page failed", func(result quickpaste.ReadOutcome) { got = result }) {
			return errors.New("standalone Quick Paste could not start its query")
		}
		select {
		case apply := <-delivery:
			apply()
		case <-ctx.Done():
			return ctx.Err()
		}
		if got != expected {
			return fmt.Errorf("standalone Quick Paste got outcome %v, expected %v", got, expected)
		}
		return nil
	}
	if err := query("stale", previous, quickpaste.PageFailed); err != nil {
		return err
	}
	stale := panel.CaptureView("Protected")
	fresh, err := stateReader.State(ctx)
	if err != nil {
		return err
	}
	if err := query("fresh", fresh, quickpaste.PageApplied); err != nil {
		return err
	}
	view := panel.CaptureView("Protected")
	row, shown := view.Row(&panel, 0)
	if !shown || row.Text != text {
		return errors.New("standalone Quick Paste could not read the seeded summary")
	}
	if _, accepted := panel.BeginSelection(stale, text, "old-action"); accepted {
		return errors.New("the new display accepted an action from the stale view")
	}
	selection, accepted := panel.BeginSelection(view, text, "current-action")
	if !accepted || selection.EntryID != row.ID || selection.Display != "fresh" ||
		!quickpaste.SameIdentity(selection.State, fresh) {
		return errors.New("standalone Quick Paste did not bind the action to the displayed row and Host")
	}
	return nil
}

func checkOCR(ctx context.Context, owner *client.Client, state protocol.RuntimeState, cli string) error {
	png := os.Getenv("DZC_HISTORY_FIXTURE_OCR")
	added, err := exec.CommandContext(ctx, cli, "add", "--type", "image", "@"+png).CombinedOutput()
	if err != nil {
		return fmt.Errorf("seed OCR fixture: %w: %s", err, added)
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(strings.TrimSpace(string(added)), "Added: id="), 10, 64)
	if err != nil || id <= 0 {
		return fmt.Errorf("could not identify the seeded image: %q", added)
	}
	source := ocr.ForRow(state, protocol.DesktopEntry{Id: id}, false)
	ports := historyhost.NewOCR(owner)
	var engine protocol.OcrEngineInfo
	if err := owner.DesktopCall(ctx, protocol.MethodDesktopOcrEngine, protocol.ToolCatalogParams{}, "OcrEngineInfo", &engine); err != nil {
		return err
	}
	var controller ocr.Controller
	defer controller.Reset()
	completed := make(chan func() bool, 1)
	post := func(apply func() bool) { completed <- apply }
	await := func() bool {
		select {
		case apply := <-completed:
			return apply()
		case <-ctx.Done():
			return false
		}
	}
	if !controller.Recognize(ctx, source, ports.Recognize, post) || !await() {
		return errors.New("standalone OCR failed to complete")
	}
	if !engine.Available {
		if controller.Status(source, "") != "unsupported" {
			return fmt.Errorf("unavailable %s did not report unsupported OCR", engine.EngineName)
		}
		fmt.Printf("Standalone OCR verified explicit refusal from unavailable %s\n", engine.EngineName)
		return nil
	}
	if controller.Status(source, "") != "" || controller.Preview(source).Expanded {
		return errors.New("recognition unexpectedly exposed a preview or failed")
	}
	if !controller.Open(ctx, source, ports.Preview, post) || !await() {
		return errors.New("standalone OCR did not load the stored result on demand")
	}
	result := controller.Preview(source)
	if result.Failed || strings.Join(strings.Fields(result.Text), " ") != "DESKTOP TEST" {
		return fmt.Errorf("standalone OCR could not read the result from %s", engine.EngineName)
	}
	controller.ClosePreview()
	if controller.Preview(source) != (ocr.Preview{}) {
		return errors.New("standalone OCR retained a closed preview")
	}
	stale := source
	stale.Epoch++
	if !controller.Open(ctx, stale, ports.Preview, post) || !await() {
		return errors.New("stale OCR preview did not return a terminal result")
	}
	if result := controller.Preview(stale); !result.Failed || result.Text != "" {
		return errors.New("stale privacy epoch returned OCR text")
	}
	fmt.Printf("Standalone OCR completed real recognition and lazy preview with %s\n", engine.EngineName)
	return nil
}

func checkEditors(session context.Context, state protocol.RuntimeState, row protocol.DesktopEntry, ports entryedit.Ports) error {
	load := func() (*entryedit.Controller, error) {
		editor := entryedit.NewEdit(session, state, row, false, ports)
		loaded := make(chan func(), 1)
		editor.Load(func(apply func()) { loaded <- apply })
		select {
		case apply := <-loaded:
			apply()
			if editor.State().Phase == entryedit.Ready {
				return editor, nil
			}
			editor.Close()
			return nil, errors.New("authenticated clipboard body failed to load")
		case <-session.Done():
			editor.Close()
			return nil, session.Err()
		}
	}
	save := func(editor *entryedit.Controller, text string) (bool, error) {
		draft := editor.State().Draft
		draft.Text = text
		editor.SetDraft(draft)
		saved := make(chan func() bool, 1)
		if !editor.Save(false, func(apply func() bool) { saved <- apply }) {
			return false, errors.New("editor did not dispatch the expected save")
		}
		select {
		case apply := <-saved:
			return apply(), nil
		case <-session.Done():
			return false, session.Err()
		}
	}
	first, err := load()
	if err != nil {
		return err
	}
	defer first.Close()
	second, err := load()
	if err != nil {
		return err
	}
	defer second.Close()
	if closed, err := save(first, "First editor saved"); err != nil || !closed {
		return fmt.Errorf("first editor did not save against its original body: %v", err)
	}
	if closed, err := save(second, "Preserved conflicting draft"); err != nil || closed {
		return fmt.Errorf("second editor was not rejected on conflict: %v", err)
	}
	if snapshot := second.State(); snapshot.Feedback != entryedit.Conflict || snapshot.Draft.Text != "Preserved conflicting draft" ||
		second.CanSave(false) {
		return fmt.Errorf("conflict did not preserve the retired draft: %+v", snapshot)
	}
	reopened, err := load()
	if err != nil {
		return err
	}
	defer reopened.Close()
	if reopened.State().Draft.Text != "First editor saved" {
		return errors.New("the rejected edit replaced the persisted body")
	}
	addition := entryedit.NewAddition(session, state, "editor fixture", ports)
	defer addition.Close()
	addition.SetDraft(entryedit.Draft{Kind: "code"})
	if closed, err := save(addition, "Standalone tagged draft"); err != nil || !closed {
		return fmt.Errorf("tagged manual editor did not save: %v", err)
	}
	return nil
}
