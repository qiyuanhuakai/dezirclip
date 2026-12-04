package texttransform

import (
	"context"
	"errors"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestTransformCopyKeepsRevealAuthorityUntilTheOffer(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "host-a", PrivacyEpoch: 5}
	request, ok := PrepareCopy(state, protocol.DesktopEntry{Id: 11, ContentType: "text"}, 7, "uppercase", true)
	if !ok || request.Current(state, 8) {
		t.Fatal("transform copy did not bind a presentation")
	}
	unknown := errors.New("transform copy delivery unknown")
	refused := &client.RemoteError{Code: protocol.WireErrorCodeUnsupportedCapability}
	for _, initial := range []error{nil, unknown, refused} {
		var sent protocol.DesktopTransformCopyParams
		offers := 0
		err := request.Run(t.Context(), CopyPorts{
			Write: func(_ context.Context, params protocol.DesktopTransformCopyParams) error {
				sent = params
				return initial
			},
			ForegroundOffer: func(_ context.Context, params protocol.DesktopTransformCopyParams) error {
				offers++
				if params != sent {
					t.Fatal("foreground offer received a different request")
				}
				return nil
			},
		})
		if sent.Id != 11 || !sent.Reveal || sent.ServiceInstanceId != state.ServiceInstanceId || sent.ExpectedEpoch != 5 {
			t.Fatal("the copy did not preserve the selected entry and reveal")
		}
		if initial == refused && (err != nil || offers != 1) || initial != refused && (err != initial || offers != 0) {
			t.Fatalf("copy initial=%v result=%v offers=%d", initial, err, offers)
		}
	}
}
