package application

import (
	"context"
	"github.com/MoeForge/moego/base64"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func EmojiFavorites(ctx context.Context, owner *client.Client, epoch uint64, path *string) (protocol.EmojiFavoritesResult, error) {
	return FavoriteRequest(ctx, owner, protocol.EmojiFavoritesParams{
		ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch, Path: path,
	})
}

func FavoriteRequest(ctx context.Context, owner *client.Client, params protocol.EmojiFavoritesParams) (protocol.EmojiFavoritesResult, error) {
	var result protocol.EmojiFavoritesResult
	err := owner.DesktopCall(ctx, protocol.MethodDesktopEmojiFavorites, params, "EmojiFavoritesResult", &result)
	return result, err
}

func MutateFavorite(ctx context.Context, owner *client.Client, epoch uint64, action, path string) (string, error) {
	return MutateFavoriteOwned(ctx, owner, owner.Hello().State.ServiceInstanceId, epoch, action, path)
}

func MutateFavoriteOwned(ctx context.Context, owner *client.Client, instance string, epoch uint64, action, path string) (string, error) {
	result, err := FavoriteRequest(ctx, owner, protocol.EmojiFavoritesParams{
		ServiceInstanceId: instance, ExpectedEpoch: epoch, Path: &path, Mutation: &action,
	})
	if err != nil || action == "remove" {
		return "", err
	}
	if len(result.Paths) != 1 {
		return "", client.ErrProtocol
	}
	return result.Paths[0], nil
}

// Browser drops may supply bytes without a filesystem path. Only the temporary path crosses IPC.
func ImportFavoriteData(ctx context.Context, owner *client.Client, epoch uint64, dataURL string) (string, error) {
	return ImportFavoriteDataOwned(ctx, owner, owner.Hello().State.ServiceInstanceId, epoch, dataURL)
}

func ImportFavoriteDataOwned(ctx context.Context, owner *client.Client, instance string, epoch uint64, dataURL string) (string, error) {
	header, payload, ok := strings.Cut(dataURL, ",")
	const limit = 16 << 20
	if !ok || !strings.HasPrefix(header, "data:image/") || !strings.HasSuffix(header, ";base64") || len(payload) > base64.StdEncoding.EncodedLen(limit) {
		return "", errors.New("invalid favorite image")
	}
	staging, err := os.CreateTemp("", "dzc-emoji-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(staging.Name())
	n, copyErr := io.Copy(staging, io.LimitReader(base64.NewDecoder(base64.StdEncoding, strings.NewReader(payload)), limit+1))
	closeErr := staging.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	if n == 0 || n > limit {
		return "", errors.New("invalid favorite image size")
	}
	return MutateFavoriteOwned(ctx, owner, instance, epoch, "import", staging.Name())
}
