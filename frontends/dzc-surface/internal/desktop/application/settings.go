package application

import (
	"context"
	"github.com/MoeForge/moego/json"
	"errors"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func SetSetting(ctx context.Context, host *client.Client, key, value string, epoch uint64) error {
	return SetSettingOwned(ctx, host, key, value, protocol.LibraryStateParams{
		ServiceInstanceId: host.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch,
	})
}

func SetSettingOwned(ctx context.Context, host *client.Client, key, value string, scope protocol.LibraryStateParams) error {
	instance, epoch := scope.ServiceInstanceId, scope.ExpectedEpoch
	method := protocol.DesktopSettingMethod(key)
	var params any
	switch method {
	case protocol.MethodDesktopApplicationsSelect:
		params = protocol.ApplicationSelection{ServiceInstanceId: instance, ExpectedEpoch: epoch, Key: key, Value: value}
	case protocol.MethodDesktopSettingsViewSet:
		params = protocol.ViewSettingParams{ServiceInstanceId: instance, ExpectedEpoch: epoch, Key: key, Value: value}
	case protocol.MethodDesktopQueueConfigure:
		params = protocol.QueueSettingParams{ServiceInstanceId: instance, ExpectedEpoch: epoch, Key: key, Value: value}
	case protocol.MethodDesktopSettingsCaptureSet:
		params = protocol.CaptureSettingParams{ServiceInstanceId: instance, ExpectedEpoch: epoch, Key: key, Value: value}
	default:
		return errors.New("UnsupportedDesktopSetting")
	}
	return ApplyOperation(ctx, host, method, params)
}

func (r LibraryReader) CurrentPreferencesJSON(ctx context.Context) (json.RawMessage, error) {
	status, err := PrivacyStatus(ctx, r.owner, nil)
	if err != nil {
		return nil, err
	}
	return r.readPreferences(ctx, status.State)
}

func (r LibraryReader) CurrentPreferenceValues(ctx context.Context) (map[string]string, error) {
	status, err := PrivacyStatus(ctx, r.owner, nil)
	if err != nil {
		return nil, err
	}
	return r.PreferenceValues(ctx, status.State)
}

func (r LibraryReader) PreferenceValues(ctx context.Context, state protocol.RuntimeState) (map[string]string, error) {
	prefs, err := decodePreferenceValues(r.readPreferences(ctx, state))
	if err == nil && r.prepareAppearance != nil {
		r.prepareAppearance(ctx, r.owner, state, prefs)
	}
	return prefs, err
}

func decodePreferenceValues(values json.RawMessage, err error) (map[string]string, error) {
	if err != nil {
		return nil, err
	}
	var settings map[string]string
	if err := json.Unmarshal(values, &settings); err != nil {
		return nil, err
	}
	return settings, nil
}

func (r LibraryReader) readPreferences(ctx context.Context, state protocol.RuntimeState) (json.RawMessage, error) {
	params := protocol.LibraryStateParams{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch}
	var preferences protocol.DesktopPreferences
	_, err := r.ReadSnapshot(ctx, protocol.MethodDesktopSettingsPreferences, params, "DesktopPreferences", &preferences, params.ExpectedEpoch)
	return preferences.Values, err
}

func SetWindowPinned(ctx context.Context, owner *client.Client, pinned bool, epoch uint64) error {
	return ApplyOperation(ctx, owner, protocol.MethodDesktopWindowPin, protocol.WindowPinParams{
		ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch, Pinned: pinned,
	})
}

func PasteQueue(ctx context.Context, owner *client.Client, epoch uint64) ([]int64, error) {
	var result protocol.QueueState
	params := protocol.LibraryStateParams{ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch}
	err := owner.DesktopCall(ctx, protocol.MethodDesktopQueueGet, params, "QueueState", &result)
	return result.Ids, err
}

func SetPasteQueue(ctx context.Context, owner *client.Client, epoch uint64, ids []int64) error {
	for _, id := range ids {
		if id <= 0 {
			return errors.New("SessionQueueUnavailable")
		}
	}
	return ApplyOperation(ctx, owner, protocol.MethodDesktopQueueSet, protocol.QueueReplaceParams{
		ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch, Ids: ids,
	})
}

func (r LibraryReader) SaveWindowSize(ctx context.Context, width, height uint32) error {
	status, err := PrivacyStatus(ctx, r.owner, nil)
	if err != nil {
		return err
	}
	return SetWindowSize(ctx, r.owner, width, height, status.State.PrivacyEpoch)
}

func SetWindowSize(ctx context.Context, owner *client.Client, width, height uint32, epoch uint64) error {
	return ApplyOperation(ctx, owner, protocol.MethodDesktopWindowResize, protocol.WindowSizeParams{
		ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch, Width: width, Height: height,
	})
}

// ApplyOperation requires the Host to confirm that the requested change was applied.
func ApplyOperation(ctx context.Context, owner *client.Client, method protocol.Method, params any) error {
	var result protocol.OperationResult
	if err := owner.DesktopCall(ctx, method, params, "OperationResult", &result); err != nil {
		return err
	}
	if !result.Performed {
		return client.ErrProtocol
	}
	return nil
}
