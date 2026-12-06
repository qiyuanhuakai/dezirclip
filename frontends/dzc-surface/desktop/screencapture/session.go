package screencapture

import (
	"context"
	"errors"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type Authority struct {
	Instance string
	Epoch    uint64
}

func (a Authority) check(state protocol.RuntimeState) error {
	if a.Instance == "" || state.ServiceInstanceId != a.Instance {
		return errors.New("ClipboardHostInstanceChanged")
	}
	if state.PrivacyEpoch != a.Epoch {
		return errors.New("PrivacyEpochChanged")
	}
	return nil
}

type Session struct {
	host  *client.Client
	state protocol.RuntimeState
	frame protocol.ScreenImage
}

func Preferences(ctx context.Context, host *client.Client) (protocol.ScreenPreferences, error) {
	var pref protocol.ScreenPreferences
	err := host.Call(ctx, protocol.MethodDesktopScreenPreferences, protocol.EmptyParams{}, "ScreenPreferences", &pref)
	return pref, err
}

// Begin transfers one authenticated connection to the selection. An explicit
// Busy rejection can retry against the same original authority.
func Begin(ctx context.Context, owner *client.Client, expected *Authority, cursor *protocol.ScreenPoint, portal bool) (*Session, error) {
	var session *Session
	err := retryBusyBegin(ctx, func() (attemptErr error) {
		preflight, cancelPreflight := context.WithTimeout(ctx, 2*time.Second)
		defer cancelPreflight()
		host, err := owner.DesktopConnection(preflight)
		if err != nil {
			return err
		}
		defer func() {
			if attemptErr != nil {
				host.Close()
			}
		}()
		state := host.Hello().State
		if expected == nil {
			expected = &Authority{Instance: state.ServiceInstanceId, Epoch: state.PrivacyEpoch}
		}
		if err := expected.check(state); err != nil {
			return err
		}
		pref, err := Preferences(preflight, host)
		if err != nil {
			return err
		}
		if !pref.Enabled {
			return errors.New("ScreenshotUnavailable")
		}
		cancelPreflight()
		request := protocol.ScreenBeginParams{ServiceInstanceId: expected.Instance, ExpectedEpoch: expected.Epoch, Cursor: cursor}
		if portal {
			request.Portal = &portal
		}
		var frame protocol.ScreenImage
		if err := host.Call(ctx, protocol.MethodDesktopScreenBegin, request, "ScreenImage", &frame); err != nil {
			return err
		}
		session = &Session{host: host, state: state, frame: frame}
		return nil
	})
	return session, err
}

func (s *Session) Frame() protocol.ScreenImage { return s.frame }

func (s *Session) Close() { s.host.Close() }

func (s *Session) ReadPNG(ctx context.Context) ([]byte, error) {
	return s.host.ReadScreenPNG(ctx, s.state, s.frame)
}

func (s *Session) Check(ctx context.Context) error {
	var current protocol.RuntimeState
	if err := s.host.Call(ctx, protocol.MethodHealth, protocol.EmptyParams{}, "RuntimeState", &current); err != nil {
		return err
	}
	return s.Authority().check(current)
}

func (s *Session) Authority() Authority {
	return Authority{Instance: s.state.ServiceInstanceId, Epoch: s.state.PrivacyEpoch}
}

func (s *Session) Watch(ctx context.Context, owner *client.Client) error {
	events, err := owner.DesktopConnection(ctx)
	if err != nil {
		return err
	}
	defer events.Close()
	cursor := s.state.EventSequence
	for ctx.Err() == nil {
		var update protocol.EventsResult
		wait := uint16(1000)
		err := events.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeParams{AfterSequence: cursor, WaitMs: &wait}, "EventsResult", &update)
		if err != nil {
			return err
		}
		if err := s.Authority().check(update.State); err != nil {
			return err
		}
		cursor = update.State.EventSequence
	}
	return ctx.Err()
}

func (s *Session) CropAndDeliver(ctx context.Context, x, y int64, width, height uint32, saveToHistory bool) error {
	params := protocol.ScreenCropParams{
		ServiceInstanceId: s.state.ServiceInstanceId, ExpectedEpoch: s.state.PrivacyEpoch,
		Token: s.frame.Token, X: x, Y: y, Width: width, Height: height,
	}
	var cropped protocol.ScreenImage
	if err := s.host.Call(ctx, protocol.MethodDesktopScreenCrop, params, "ScreenImage", &cropped); err != nil {
		return err
	}
	_, err := s.deliver(ctx, cropped.Token, saveToHistory, false)
	return err
}

func (s *Session) Deliver(ctx context.Context, saveToHistory, preview bool) (protocol.ScreenFinishResult, error) {
	return s.deliver(ctx, s.frame.Token, saveToHistory, preview)
}

func (s *Session) deliver(ctx context.Context, token string, saveToHistory, preview bool) (protocol.ScreenFinishResult, error) {
	request := protocol.ScreenSessionParams{ServiceInstanceId: s.state.ServiceInstanceId, ExpectedEpoch: s.state.PrivacyEpoch, Token: token}
	if saveToHistory {
		var saved protocol.OperationResult
		err := s.host.Call(ctx, protocol.MethodDesktopScreenSave, request, "OperationResult", &saved)
		if err == nil && !saved.Performed {
			err = errors.New("ScreenshotHistoryNotSaved")
		}
		return protocol.ScreenFinishResult{}, err
	}
	if preview {
		request.Preview = &preview
	}
	var result protocol.ScreenFinishResult
	err := s.host.Call(ctx, protocol.MethodDesktopScreenFinish, request, "ScreenFinishResult", &result)
	if err == nil && !result.Copied {
		err = client.ErrProtocol
	}
	return result, err
}
