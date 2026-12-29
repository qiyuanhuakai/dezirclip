package client

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net"
	"runtime"
	"sync"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

// Exercise actual v1 framing, correlation, schema validation and chunk assembly.
// The synthetic server never opens a real clipboard, screen or history.
func transferScreen(ctx context.Context, data []byte, stop int, width uint32) ([]byte, error) {
	local, peer := net.Pipe()
	state := protocol.RuntimeState{ServiceInstanceId: "fixture-service", PrivacyEpoch: 7}
	c := &Client{conn: local, hello: protocol.HelloResult{State: state}}
	token := "00000000-0000-4000-8000-000000000042"
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer peer.Close()
		for offset := 0; offset < len(data); {
			buf, err := readFrame(peer)
			if err != nil || offset == stop {
				return
			}
			var request protocol.Request
			var params protocol.ScreenReadParams
			if json.Unmarshal(buf, &request) != nil || request.Method != protocol.MethodDesktopScreenRead ||
				json.Unmarshal(request.Params, &params) != nil || params.Token != token || params.ExpectedEpoch != state.PrivacyEpoch || params.ServiceInstanceId != state.ServiceInstanceId || int(params.Offset) != offset {
				return
			}
			end := min(len(data), offset+(192<<10))
			payload, err := json.Marshal(protocol.ScreenChunk{DataBase64: base64.StdEncoding.EncodeToString(data[offset:end]), NextOffset: uint32(end), Finished: end == len(data)})
			if err != nil {
				return
			}
			raw, err := json.Marshal(protocol.Response{RequestId: request.RequestId, Result: pointer(json.RawMessage(payload))})
			if err != nil || writeFrame(peer, raw) != nil {
				return
			}
			offset = end
		}
	}()
	out, err := c.ReadScreenPNG(ctx, state, protocol.ScreenImage{Token: token, Width: width, Height: 1024, PngBytes: uint32(len(data))})
	c.Close()
	<-done
	return out, err
}

func TestScreenPNGTransferAndRecovery(t *testing.T) {
	if testing.Short() {
		t.Skip("5 MiB multi-frame transfer")
	}
	const width = 1280
	img := image.NewNRGBA(image.Rect(0, 0, width, 1024))
	for i := range img.Pix {
		img.Pix[i] = byte((i >> 6) ^ i)
	}
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if buf.Len() <= 5<<20 {
		t.Fatal("expected a 5 MiB PNG")
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, test := range []struct {
		ctx   context.Context
		stop  int
		width uint32
	}{{cancelled, -1, width}, {context.Background(), 192 << 10, width}, {context.Background(), -1, width + 1}} {
		if out, err := transferScreen(test.ctx, buf.Bytes(), test.stop, test.width); err == nil || out != nil {
			t.Fatal("failed transfer returned a partial image")
		}
	}
	for round := 0; round < 3; round++ {
		var group sync.WaitGroup
		for i := 0; i < 2; i++ {
			group.Add(1)
			go func() {
				defer group.Done()
				out, err := transferScreen(context.Background(), buf.Bytes(), -1, width)
				if err != nil || !bytes.Equal(out, buf.Bytes()) {
					t.Errorf("screen bytes changed: %v", err)
				}
			}()
		}
		group.Wait()
		var peak, live runtime.MemStats
		runtime.ReadMemStats(&peak)
		runtime.GC()
		runtime.ReadMemStats(&live)
		t.Logf("round=%d pre_gc=%d post_gc=%d total_alloc=%d", round, peak.HeapAlloc, live.HeapAlloc, live.TotalAlloc)
	}
}
