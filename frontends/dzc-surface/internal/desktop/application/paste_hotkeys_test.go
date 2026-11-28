package application

import (
	"context"
	"slices"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestQueueStatusUsesCompactReplyAndFallsBackForEarlierHosts(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		var methods []protocol.Method
		params := protocol.LibraryStateParams{ServiceInstanceId: "fixture", ExpectedEpoch: 7}
		preferences := protocol.QueuePreferences{Sequential: true, PasteMethod: "ctrl_v"}
		status, err := ReadQueueStatus(context.Background(), func(_ context.Context, method protocol.Method, supplied any, _ string, result any) error {
			methods = append(methods, method)
			if supplied != params {
				t.Fatal("queue query did not preserve the original instance and epoch")
			}
			switch response := result.(type) {
			case *protocol.QueueStatus:
				if legacy {
					return &client.RemoteError{Code: protocol.WireErrorCodeInvalidRequest}
				}
				*response = protocol.QueueStatus{Count: 2, Revision: "fixture-revision", Preferences: preferences}
			case *protocol.QueueState:
				*response = protocol.QueueState{Ids: []int64{21, 22}, Revision: "fixture-revision", Preferences: preferences}
			default:
				t.Fatalf("unexpected response type %T", result)
			}
			return nil
		}, params)
		expected := []protocol.Method{protocol.MethodDesktopQueueStatus}
		if legacy {
			expected = append(expected, protocol.MethodDesktopQueueGet)
		}
		if err != nil || status.Count != 2 || status.Revision != "fixture-revision" || status.Preferences != preferences ||
			!slices.Equal(methods, expected) {
			t.Fatalf("legacy=%t methods=%v status=%+v error=%v", legacy, methods, status, err)
		}
	}
}
