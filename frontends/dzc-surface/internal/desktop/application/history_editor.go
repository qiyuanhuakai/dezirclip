package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"github.com/MoeForge/moego/json"
	"errors"
	"io"
	"unicode/utf8"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/entryedit"
)

// EntryEdit binds a draft to the authorized content it was opened from.
type EntryEdit struct {
	target protocol.DesktopEntryParams
	digest string
}

var ErrEntryTextTooLarge = errors.New("clipboard entry text is too large")

func EntryTextFits(content string, editing bool) bool {
	if len(content) > maxManualEntryBytes {
		return false
	}
	if !editing {
		return true
	}
	if utf8.RuneCountInString(content) > 524288 {
		return false
	}
	encoded, _ := json.Marshal(content)
	return len(encoded) <= protocol.MaxFrameBytes-4096
}

func (r LibraryReader) LoadEntryEdit(ctx context.Context, target protocol.DesktopEntryParams, timestamp int64, kind string) (string, EntryEdit, error) {
	entry, _, err := r.Entry(ctx, target)
	if err != nil {
		return "", EntryEdit{}, err
	}
	if entry.Timestamp != timestamp || entry.ContentType != kind || !entryedit.SupportsKind(kind) {
		return "", EntryEdit{}, client.ErrProtocol
	}
	if !EntryTextFits(entry.Content, true) {
		return "", EntryEdit{}, ErrEntryTextTooLarge
	}
	digest := sha256.New()
	_, _ = io.WriteString(digest, kind)
	_, _ = digest.Write([]byte{0})
	_, _ = io.WriteString(digest, entry.Content)
	return entry.Content, EntryEdit{target: target, digest: hex.EncodeToString(digest.Sum(nil))}, nil
}

func (r LibraryReader) SaveEntryEdit(ctx context.Context, edit EntryEdit, content string, confirmPersistence bool) error {
	if edit.digest == "" {
		return client.ErrProtocol
	}
	_, err := MutateEntry(ctx, r.owner, protocol.DesktopMutationParams{
		Id: edit.target.Id, ServiceInstanceId: edit.target.ServiceInstanceId, ExpectedEpoch: edit.target.ExpectedEpoch,
		Action: "edit", Content: &content, ConfirmPersistence: &confirmPersistence, Reveal: edit.target.Reveal,
		ExpectedEntrySha256: &edit.digest,
	})
	return err
}

func (r LibraryReader) AddEntryText(ctx context.Context, scope protocol.LibraryStateParams, kind, content, tag string, confirmPersistence bool) error {
	tags := []string{}
	if tag != "" {
		tags = append(tags, tag)
	}
	_, err := AddManual(ctx, r.owner, content, protocol.ManualEntryParams{
		ServiceInstanceId: scope.ServiceInstanceId, ExpectedEpoch: scope.ExpectedEpoch,
		ContentType: kind, Tags: tags, ConfirmPersistence: confirmPersistence,
	})
	return err
}
