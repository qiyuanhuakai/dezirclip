package backupexport

import (
	"strings"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestExportBindsPickerAndValidatedPayloadToOriginalHost(t *testing.T) {
	authority := protocol.LibraryStateParams{ServiceInstanceId: "original", ExpectedEpoch: 7}
	c := New(authority)
	c.SetFormat("encrypted")
	picker := c.BeginSelection(authority)
	if picker == nil || !picker.Encrypted() {
		t.Fatal("encrypted export did not request the encrypted destination picker")
	}
	c.FinishSelection(picker, authority, "archive.dzc", nil)
	c.SetPassphrases(strings.Repeat("😀", 11), "")
	if c.BeginExport(authority) != nil || !c.View().PassphraseError || !c.View().ConfirmationError {
		t.Fatal("export accepted a short, unconfirmed passphrase")
	}
	passphrase := strings.Repeat("😀", 12)
	c.SetPassphrases(passphrase, passphrase)
	request := c.BeginExport(authority)
	if request == nil {
		t.Fatal("valid encrypted export was rejected")
	}
	params := request.Params()
	if params.Path != "archive.dzc" || params.Format != "encrypted" || params.Passphrase == nil ||
		*params.Passphrase != passphrase || params.ServiceInstanceId != "original" || params.ExpectedEpoch != 7 {
		t.Fatal("export changed the confirmed payload")
	}
	if c.BeginExport(authority) != nil {
		t.Fatal("export accepted a duplicate submission")
	}
	if c.FinishExport(request, protocol.LibraryStateParams{ServiceInstanceId: "replacement", ExpectedEpoch: 7}, nil) {
		t.Fatal("a replacement Host received an obsolete success")
	}
	if view := c.View(); view.Path != "" || view.Passphrase != "" {
		t.Fatal("superseded export retained its previous path or secret")
	}
}
