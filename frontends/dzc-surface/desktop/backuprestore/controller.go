// Package backuprestore owns the selection, preview and confirmation of a backup import.
package backuprestore

import (
	"errors"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type Authority struct {
	HostInstanceID string
	Epoch          uint64
}

type Target struct {
	Path string
	Authority
}

type Failure uint8

const (
	NoFailure Failure = iota
	PickerFailed
	PreviewFailed
	ImportFailed
	SourceChanged
	PrivateSession
)

type Selection struct {
	authority Authority
}

type selectedFile struct {
	target       Target
	finished     bool
	ready        bool
	encrypted    bool
	sourceSHA256 string
	pending      *inspectionAttempt
}

type Inspection struct {
	attempt *inspectionAttempt
}

type inspectionAttempt struct {
	file *selectedFile
}

func (i Inspection) Target() Target { return i.attempt.file.target }

type Submission struct {
	params protocol.BackupImportParams
}

func (s *Submission) Params() protocol.BackupImportParams { return s.params }

// Controller is owned by one presentation. Its zero value selects merge mode.
type Controller struct {
	file              *selectedFile
	picker            *Selection
	submission        *Submission
	mode              string
	confirmed         bool
	passphrase        string
	passphraseMissing bool
	failure           Failure
	preview           []string
	previewAllowed    bool
	resumePreview     bool
}

func (c *Controller) Busy() bool {
	return c.picker != nil || c.submission != nil || (c.file != nil && c.file.pending != nil)
}

func (c *Controller) BeginSelection(authority Authority) *Selection {
	if c.Busy() || authority.HostInstanceID == "" {
		return nil
	}
	c.failure = NoFailure
	c.picker = &Selection{authority: authority}
	return c.picker
}

// FinishSelection reports whether the chosen file needs to be inspected.
func (c *Controller) FinishSelection(selection *Selection, current Authority, path string, err error) bool {
	if selection == nil || c.picker != selection {
		return false
	}
	c.picker = nil
	if selection.authority != current {
		c.clearFile()
		return false
	}
	if err != nil {
		c.failure = PickerFailed
		return false
	}
	if path == "" {
		return false
	}
	c.clearFile()
	c.file = &selectedFile{target: Target{Path: path, Authority: selection.authority}}
	return true
}

func (c *Controller) Path() string {
	if c.file == nil {
		return ""
	}
	return c.file.target.Path
}

func (c *Controller) Mode() string {
	if c.mode == "replace" {
		return c.mode
	}
	return "merge"
}

func (c *Controller) SetMode(mode string) {
	if c.Busy() || mode == c.Mode() || (mode != "merge" && mode != "replace") {
		return
	}
	c.mode, c.confirmed = mode, false
	if c.Ready() {
		c.failure = NoFailure
	}
}

func (c *Controller) Confirmed() bool { return c.confirmed }

func (c *Controller) SetConfirmed(confirmed bool) {
	if !c.Busy() {
		c.confirmed = confirmed && c.SourceBound() && c.Mode() == "replace"
	}
}

func (c *Controller) Ready() bool { return c.file != nil && c.file.ready }

func (c *Controller) SourceBound() bool { return c.Ready() && c.file.sourceSHA256 != "" }

func (c *Controller) Encrypted() bool { return c.Ready() && c.file.encrypted }

func (c *Controller) Passphrase() string { return c.passphrase }

func (c *Controller) SetPassphrase(passphrase string) {
	if !c.Busy() && c.Encrypted() {
		c.passphrase = passphrase
	}
}

func (c *Controller) PassphraseMissing() bool { return c.passphraseMissing }

func (c *Controller) Failure() Failure { return c.failure }

func (c *Controller) Preview() []string { return c.preview }

func (c *Controller) HidePreview() bool {
	hadPreview := len(c.preview) != 0
	c.resumePreview = c.resumePreview || hadPreview || c.previewAllowed
	c.preview, c.previewAllowed = nil, false
	return hadPreview
}

func (c *Controller) BeginInspection(current Authority) (Inspection, bool) {
	if c.file == nil || c.Busy() || c.file.target.Authority != current {
		return Inspection{}, false
	}
	// A preview can be shown again after rechecking the originally inspected bytes.
	if c.file.finished && !(c.resumePreview && c.SourceBound() && !c.Encrypted()) {
		return Inspection{}, false
	}
	c.file.pending = &inspectionAttempt{file: c.file}
	c.previewAllowed, c.resumePreview = true, false
	return Inspection{attempt: c.file.pending}, true
}

func (c *Controller) FinishInspection(request Inspection, current Authority, result protocol.BackupInspection, err error) {
	file := c.file
	if request.attempt == nil || file != request.attempt.file || file.pending != request.attempt {
		return
	}
	if file.target.Authority != current {
		c.clearFile()
		return
	}
	file.pending = nil
	allowPreview := c.previewAllowed
	c.previewAllowed = false
	var sourceSHA256 string
	if result.SourceSha256 != nil {
		sourceSHA256 = *result.SourceSha256
	}
	if !file.finished {
		file.finished, file.ready, file.encrypted = true, err == nil, result.Encrypted
		file.sourceSHA256 = sourceSHA256
	}
	if err != nil {
		c.resumePreview = false
		c.failure = PreviewFailed
		return
	}
	if sourceSHA256 != file.sourceSHA256 || result.Encrypted != file.encrypted {
		c.clearFile()
		c.failure = SourceChanged
		return
	}
	if len(result.Entries) == 0 {
		c.resumePreview = false
	}
	if allowPreview {
		preview := make([]string, 0, len(result.Entries))
		for _, row := range result.Entries {
			preview = append(preview, row.Content)
		}
		c.preview = preview
	}
}

func (c *Controller) CanSubmit() bool {
	return !c.Busy() && c.Ready() && (c.Mode() != "replace" || (c.SourceBound() && c.confirmed))
}

func (c *Controller) BeginImport(current Authority) *Submission {
	if !c.CanSubmit() {
		return nil
	}
	c.passphraseMissing = false
	c.failure = NoFailure
	if c.file.target.Authority != current {
		c.clearFile()
		c.failure = PreviewFailed
		return nil
	}
	params := protocol.BackupImportParams{
		Path: c.file.target.Path, Mode: c.Mode(),
		ServiceInstanceId: current.HostInstanceID, ExpectedEpoch: current.Epoch,
	}
	if c.SourceBound() {
		digest := c.file.sourceSHA256
		params.ExpectedSourceSha256 = &digest
	}
	if c.Encrypted() {
		if c.passphrase == "" {
			c.passphraseMissing = true
			return nil
		}
		passphrase := c.passphrase
		params.Passphrase = &passphrase
	}
	c.submission = &Submission{params: params}
	return c.submission
}

func (c *Controller) FinishImport(submission *Submission, current Authority, err error) bool {
	if submission == nil || c.submission != submission {
		return false
	}
	c.submission = nil
	if c.file.target.Authority != current {
		c.clearFile()
		return false
	}
	if err == nil {
		c.Retire()
		return true
	}
	c.failure = ImportFailed
	var remote *client.RemoteError
	if errors.As(err, &remote) {
		switch remote.Code {
		case protocol.WireErrorCodeBackupSourceChanged:
			c.clearFile()
			c.failure = SourceChanged
		case protocol.WireErrorCodePrivacySessionActive:
			c.failure = PrivateSession
		}
	}
	return false
}

func (c *Controller) clearFile() {
	c.file = nil
	c.confirmed = false
	c.passphrase, c.passphraseMissing = "", false
	c.preview, c.previewAllowed, c.resumePreview = nil, false, false
}

func (c *Controller) Retire() { *c = Controller{} }
