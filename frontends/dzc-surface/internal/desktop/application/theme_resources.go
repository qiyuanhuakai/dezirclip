package application

import (
	"context"
	"crypto/sha256"
	"github.com/MoeForge/moego/base64"
	"encoding/hex"
	"errors"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

// PrepareAppearance runs on the snapshot worker. Window creation stays on
// the renderer thread. No bytes, handles or paths are added to preferences.
type PrepareAppearance func(context.Context, *client.Client, protocol.RuntimeState, map[string]string)

func (r LibraryReader) WithAppearance(prepare PrepareAppearance) LibraryReader {
	r.prepareAppearance = prepare
	return r
}

var errThemeData = errors.New("InvalidThemeData")

// ReadThemePackage never fetches by path. A replacement with the same ID
// cannot satisfy the original digest, even across two reads of one package.
func ReadThemePackage(ctx context.Context, owner *client.Client, state protocol.RuntimeState, id, hash string, size int) ([]byte, error) {
	if id == "" || size <= 0 || size > 8<<20 || len(hash) != 64 {
		return nil, errThemeData
	}
	peer, err := owner.DesktopConnection(ctx)
	if err != nil {
		return nil, err
	}
	defer peer.Close()
	if peer.Hello().State.ServiceInstanceId != state.ServiceInstanceId || peer.Hello().State.PrivacyEpoch != state.PrivacyEpoch {
		return nil, client.ErrProtocol
	}
	return readThemeParts(hash, size, func(offset uint32) (protocol.ThemeChunk, error) {
		params := protocol.ThemeChunkParams{Id: id, ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch, Sha256: hash, Offset: offset}
		var part protocol.ThemeChunk
		err := peer.Call(ctx, protocol.MethodDesktopThemesChunk, params, "ThemeChunk", &part)
		return part, err
	})
}

func readThemeParts(hash string, size int, read func(uint32) (protocol.ThemeChunk, error)) ([]byte, error) {
	if size <= 0 || size > 8<<20 || len(hash) != 64 {
		return nil, errThemeData
	}
	data := make([]byte, 0, size)
	for len(data) < size {
		part, err := read(uint32(len(data)))
		if err != nil {
			return nil, err
		}
		if int(part.Offset) != len(data) || len(part.Data) > 174764 {
			return nil, errThemeData
		}
		chunk, err := base64.StdEncoding.Strict().DecodeString(part.Data)
		if err != nil || len(chunk) != min(128<<10, size-len(data)) {
			return nil, errThemeData
		}
		data = append(data, chunk...)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != hash {
		return nil, errThemeData
	}
	return data, nil
}
