package clitools

import "context"

type Info struct {
	Path              string `json:"cli_path"`
	Version           string `json:"cli_version"`
	CLIGuide          string `json:"skill_path"`
	ThemeGuide        string `json:"theme_skill_path"`
	OnPath            bool   `json:"cli_on_path"`
	RegisteredForUser bool   `json:"cli_registered_for_user"`
	PathCLI           string `json:"path_cli_path"`
	PathVersion       string `json:"path_cli_version"`
	PathConflict      bool   `json:"cli_path_conflict"`
}

type PathResult struct {
	PathEntry           string `json:"path_entry"`
	AlreadyLinked       bool   `json:"already_linked"`
	RequiresNewTerminal bool   `json:"requires_new_terminal"`
}

type Action string

const (
	Read      Action = "info"
	Register  Action = "add-to-path"
	OpenCLI   Action = "open-cli-guide"
	OpenTheme Action = "open-theme-guide"
)

type Status uint8

const (
	Loading Status = iota
	Failed
	Conflict
	Ready
	Registered
	Missing
	NotFound
)

type NoticeKind uint8

const (
	NoNotice NoticeKind = iota
	PathAdded
	PathAlreadyLinked
	PathRequiresTerminal
	RegistrationFailed
	GuideFailed
)

type Notice struct {
	Kind   NoticeKind
	Detail string
}

type Request struct {
	action Action
}

type Operations struct {
	Read     func(context.Context) (*Info, error)
	Register func(context.Context) (PathResult, error)
	Open     func(context.Context, Action) error
}

type Result struct {
	info       *Info
	readFailed bool
	notice     Notice
}

type Controller struct {
	info       *Info
	readFailed bool
	pending    *Request
	notice     Notice
}

func (s *Controller) Info() Info {
	if s.info == nil {
		return Info{}
	}
	return *s.info
}

func (s *Controller) Notice() Notice  { return s.notice }
func (s *Controller) Busy() bool      { return s.pending != nil }
func (s *Controller) NeedsLoad() bool { return s.info == nil && !s.readFailed && !s.Busy() }

func (s *Controller) Status() Status {
	switch {
	case s.pending != nil && s.pending.action == Read:
		return Loading
	case s.readFailed:
		return Failed
	case s.info == nil:
		return Loading
	case s.info.PathConflict:
		return Conflict
	case s.info.OnPath:
		return Ready
	case s.info.RegisteredForUser:
		return Registered
	case s.info.Path != "":
		return Missing
	default:
		return NotFound
	}
}

func (s *Controller) Registering() bool {
	return s.pending != nil && s.pending.action == Register
}

func (s *Controller) CanOpen(action Action) bool {
	if s.Busy() || s.info == nil {
		return false
	}
	switch action {
	case OpenCLI:
		return s.info.CLIGuide != ""
	case OpenTheme:
		return s.info.ThemeGuide != ""
	default:
		return false
	}
}

func (s *Controller) Begin(action Action) *Request {
	if s.Busy() {
		return nil
	}
	switch action {
	case Read:
		if s.info != nil && !s.readFailed {
			return nil
		}
	case Register:
		if s.Status() != Missing {
			return nil
		}
		s.notice = Notice{}
	default:
		if !s.CanOpen(action) {
			return nil
		}
	}
	s.pending = &Request{action: action}
	return s.pending
}

// Execute checks for a potentially committed PATH change after every registration attempt.
func Execute(ctx context.Context, request *Request, operations Operations) Result {
	var result Result
	switch request.action {
	case Register:
		path, err := operations.Register(ctx)
		result.notice = registrationNotice(path, err)
		fallthrough
	case Read:
		info, err := operations.Read(ctx)
		result.info, result.readFailed = info, err != nil || info == nil
	default:
		if err := operations.Open(ctx, request.action); err != nil {
			result.notice = Notice{Kind: GuideFailed, Detail: err.Error()}
		}
	}
	return result
}

func registrationNotice(path PathResult, err error) Notice {
	if err != nil {
		return Notice{Kind: RegistrationFailed, Detail: err.Error()}
	}
	kind := PathAdded
	if path.AlreadyLinked {
		kind = PathAlreadyLinked
	} else if path.RequiresNewTerminal {
		kind = PathRequiresTerminal
	}
	return Notice{Kind: kind, Detail: path.PathEntry}
}

func (s *Controller) Complete(request *Request, result Result) bool {
	if request == nil || request != s.pending {
		return false
	}
	s.pending = nil
	if request.action == Register || request.action == Read {
		s.readFailed = result.readFailed
		if !s.readFailed {
			s.info = result.info
		}
	}
	if result.notice.Kind != NoNotice {
		s.notice = result.notice
	}
	return true
}
