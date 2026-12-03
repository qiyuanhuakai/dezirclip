package backupexport

import (
	"errors"
	"unicode/utf8"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type Failure uint8

const (
	NoFailure Failure = iota
	PickerFailed
	ExportFailed
	ProtectedContent
	PrivateSession
)

type View struct {
	Format, Path, Passphrase, Confirmation string
	PassphraseError, ConfirmationError     bool
	Failure                                Failure
}

type Selection struct {
	encrypted bool
}

func (s *Selection) Encrypted() bool { return s.encrypted }

type Submission struct {
	params protocol.BackupExportParams
}

func (s *Submission) Params() protocol.BackupExportParams { return s.params }

// Controller belongs to one export dialog and its original Host authorization.
type Controller struct {
	authority protocol.LibraryStateParams
	view      View
	selection *Selection
	request   *Submission
}

func New(authority protocol.LibraryStateParams) Controller {
	return Controller{authority: authority, view: View{Format: "json"}}
}

func (c *Controller) View() View { return c.view }

func (c *Controller) Busy() bool { return c.selection != nil || c.request != nil }

func (c *Controller) CanSubmit() bool { return !c.Busy() && c.view.Path != "" }

func (c *Controller) SetFormat(format string) {
	if !c.Busy() && format != c.view.Format && (format == "json" || format == "encrypted") {
		c.view = View{Format: format}
	}
}

func (c *Controller) SetPassphrases(passphrase, confirmation string) {
	if !c.Busy() && c.view.Format == "encrypted" {
		c.view.Passphrase, c.view.Confirmation = passphrase, confirmation
	}
}

func (c *Controller) current(authority protocol.LibraryStateParams) bool {
	return c.authority.ServiceInstanceId != "" && authority == c.authority
}

func (c *Controller) revoke() {
	c.view = View{Format: "json", Failure: ExportFailed}
	c.authority = protocol.LibraryStateParams{}
	c.selection, c.request = nil, nil
}

func (c *Controller) BeginSelection(authority protocol.LibraryStateParams) *Selection {
	if c.Busy() {
		return nil
	}
	if !c.current(authority) {
		c.revoke()
		return nil
	}
	c.view.Failure = NoFailure
	c.selection = &Selection{encrypted: c.view.Format == "encrypted"}
	return c.selection
}

func (c *Controller) FinishSelection(selection *Selection, authority protocol.LibraryStateParams, path string, err error) {
	if selection == nil || c.selection != selection {
		return
	}
	c.selection = nil
	if !c.current(authority) {
		c.revoke()
		return
	}
	if err != nil {
		c.view.Failure = PickerFailed
	} else if path != "" {
		c.view.Path = path
	}
}

func (c *Controller) BeginExport(authority protocol.LibraryStateParams) *Submission {
	if !c.CanSubmit() {
		return nil
	}
	if !c.current(authority) {
		c.revoke()
		return nil
	}
	c.view.Failure = NoFailure
	encrypted := c.view.Format == "encrypted"
	c.view.PassphraseError = encrypted && utf8.RuneCountInString(c.view.Passphrase) < 12
	c.view.ConfirmationError = encrypted && c.view.Passphrase != c.view.Confirmation
	if c.view.PassphraseError || c.view.ConfirmationError {
		return nil
	}
	params := protocol.BackupExportParams{
		ServiceInstanceId: c.authority.ServiceInstanceId, ExpectedEpoch: c.authority.ExpectedEpoch,
		Path: c.view.Path, Format: c.view.Format,
	}
	if encrypted {
		passphrase := c.view.Passphrase
		params.Passphrase = &passphrase
	}
	c.request = &Submission{params: params}
	return c.request
}

func (c *Controller) FinishExport(request *Submission, authority protocol.LibraryStateParams, err error) bool {
	if request == nil || c.request != request {
		return false
	}
	c.request = nil
	if !c.current(authority) {
		c.revoke()
		return false
	}
	if err == nil {
		c.Retire()
		return true
	}
	c.view.Failure = ExportFailed
	var remote *client.RemoteError
	if errors.As(err, &remote) {
		switch remote.Code {
		case protocol.WireErrorCodePrivacySessionActive:
			c.view.Failure = PrivateSession
		case protocol.WireErrorCodeSensitiveAccessDenied:
			c.view.Failure = ProtectedContent
		}
	}
	return false
}

func (c *Controller) Retire() { *c = Controller{} }
