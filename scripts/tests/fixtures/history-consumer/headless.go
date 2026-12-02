//go:build !history_canvas

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/historyhost"
)

func main() {
	if err := check(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Independent history consumer passed paging, event reflow, and authorization for deletion")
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
	return nil
}
