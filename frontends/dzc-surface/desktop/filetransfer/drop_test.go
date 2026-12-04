package filetransfer

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestDropKeepsOriginalPathsAndNeverRepeatsUnknownDelivery(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "first-host", PrivacyEpoch: 3}
	paths := []string{"/one", "/two", "/one"}
	request, ok := PrepareDrop(state, paths)
	if !ok {
		t.Fatal("could not prepare a file drop")
	}
	paths[0] = "/replacement"
	replacement := state
	replacement.ServiceInstanceId = "second-host"
	if request.Current(replacement) {
		t.Fatal("the old drop appeared current in the replacement Host")
	}
	unknown := errors.New("clipboard delivery unknown")
	refused := &client.RemoteError{Code: protocol.WireErrorCodeUnsupportedCapability}
	for _, initial := range []error{unknown, refused} {
		var writes, imports int
		saved, err := request.Run(t.Context(), func(ctx context.Context, params protocol.FileDropParams) (bool, error) {
			return DispatchDrop(ctx, params, true, false, func(_ context.Context, sent protocol.FileDropParams) error {
				writes++
				if !slices.Equal(sent.Paths, []string{"/one", "/two"}) || sent.ServiceInstanceId != state.ServiceInstanceId ||
					sent.ExpectedEpoch != state.PrivacyEpoch {
					t.Fatal("drop rewrote its input or authority")
				}
				return initial
			}, func(context.Context, protocol.FileDropParams) error {
				imports++
				return nil
			})
		})
		if writes != 1 || initial == unknown && (saved || err != unknown || imports != 0) ||
			initial == refused && (!saved || err != nil || imports != 1) {
			t.Fatalf("drop result saved=%v error=%v writes=%d imports=%d", saved, err, writes, imports)
		}
	}
}
