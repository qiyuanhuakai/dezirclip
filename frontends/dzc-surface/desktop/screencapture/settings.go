package screencapture

type SettingsAction struct {
	Full      bool
	Authority Authority
}

type SettingsResult uint8

const (
	Ignored SettingsResult = iota
	RegionPresented
	FullDelivered
	CaptureFailed
)

// SettingsCapture tracks the caller's receipt separately from the resident's
// lifetime. A region action is acknowledged when the selector is visible.
type SettingsCapture struct {
	pending *SettingsAction
	failed  bool
}

func (s *SettingsCapture) Busy() bool   { return s.pending != nil }
func (s *SettingsCapture) Failed() bool { return s.failed }

func (s *SettingsCapture) Begin(full bool, authority Authority) *SettingsAction {
	if s.Busy() || authority.Instance == "" {
		return nil
	}
	s.failed = false
	s.pending = &SettingsAction{Full: full, Authority: authority}
	return s.pending
}

func (s *SettingsCapture) Complete(action *SettingsAction, authority Authority, err error) SettingsResult {
	if action == nil || action != s.pending {
		return Ignored
	}
	s.pending = nil
	if authority != action.Authority {
		return Ignored
	}
	if err != nil {
		s.failed = true
		return CaptureFailed
	}
	if action.Full {
		return FullDelivered
	}
	return RegionPresented
}

func (s *SettingsCapture) Retire() {
	*s = SettingsCapture{}
}
