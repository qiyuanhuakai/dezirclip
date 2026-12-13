package main

import (
	"context"
	"errors"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
)

// A system picker requires the presenting window. Obtain data only through
// the same authorized read and revocable file transfer as preview and drag.
func (n *nativeMain) shareWithPicker(ctx, session context.Context, ref history.EntryRef, request protocol.ShareEntryParams) (bool, error) {
	entry := protocol.DesktopEntryParams{Id: request.Id, ServiceInstanceId: request.ServiceInstanceId, ExpectedEpoch: request.ExpectedEpoch, Reveal: request.Reveal}
	row, _, err := n.library.reader().Entry(ctx, entry)
	if err != nil {
		return false, err
	}
	var files []string
	var text string
	switch row.ContentType {
	case "text", "code", "url", "link", "rich_text":
		text = row.Content
	case "image", "file", "files", "video":
		files, err = application.DragFilePaths(ctx, n.library.owner, protocol.FileDragParams{
			Id: request.Id, ServiceInstanceId: request.ServiceInstanceId, ExpectedEpoch: request.ExpectedEpoch, Reveal: request.Reveal,
		})
		if err != nil {
			return false, err
		}
	}
	if text == "" && len(files) == 0 {
		return false, errors.New("NoShareContent")
	}
	status, err := n.library.Status(ctx)
	if err != nil {
		return false, err
	}
	if status.State.ServiceInstanceId != entry.ServiceInstanceId || status.State.PrivacyEpoch != entry.ExpectedEpoch {
		return false, history.ErrActionSuperseded
	}
	err = history.ErrActionSuperseded
	mygo.RunOnMain(func() {
		if ctx.Err() != nil || n.session != session || !n.history.IsCurrent(ref) || n.window == nil || !n.window.IsVisible() || (request.Reveal && !n.canUseProtectedRow(row)) {
			return
		}
		n.focusForInteraction()
		err = n.shell.sharePicker(n.window, text, files)
	})
	return err == nil, err
}
