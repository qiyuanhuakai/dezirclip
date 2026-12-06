package clitools

import (
	"context"
	"errors"
	"testing"
)

func TestPackageToolsRetriesStatusWithoutRepeatingRegistration(t *testing.T) {
	ctx := t.Context()
	reads, writes := 0, 0
	ops := Operations{
		Read: func(context.Context) (*Info, error) {
			reads++
			switch reads {
			case 1:
				return &Info{Path: "/bin/dzc", CLIGuide: "/skills/dzc-cli"}, nil
			case 2:
				return nil, errors.New("status unavailable")
			default:
				return &Info{Path: "/bin/dzc", RegisteredForUser: true}, nil
			}
		},
		Register: func(context.Context) (PathResult, error) {
			writes++
			return PathResult{PathEntry: "/bin", RequiresNewTerminal: true}, nil
		},
	}
	var s Controller
	load := s.Begin(Read)
	s.Complete(load, Execute(ctx, load, ops))
	register := s.Begin(Register)
	if register == nil || s.Begin(Register) != nil || s.Begin(OpenCLI) != nil {
		t.Fatal("pending registration did not reserve the action slot")
	}
	registerResult := Execute(ctx, register, ops)
	s.Complete(register, registerResult)
	receipt := Notice{Kind: PathRequiresTerminal, Detail: "/bin"}
	if s.Status() != Failed || s.Notice() != receipt || s.Begin(Register) != nil {
		t.Fatal("registration receipt or read-only retry was lost after status read failed")
	}
	retry := s.Begin(Read)
	if retry == nil || s.Complete(register, registerResult) {
		t.Fatal("old registration receipt was accepted during a new read")
	}
	s.Complete(retry, Execute(ctx, retry, ops))
	if writes != 1 || reads != 3 || s.Status() != Registered || s.Notice() != receipt {
		t.Fatalf("status retry changed registration: writes=%d reads=%d status=%v notice=%v", writes, reads, s.Status(), s.Notice())
	}
}

func TestPackageToolsChecksUncertainWritesAndConflicts(t *testing.T) {
	reads, writes, opens := 0, 0, 0
	ops := Operations{
		Read: func(context.Context) (*Info, error) {
			reads++
			info := &Info{Path: "/bin/dzc", CLIGuide: "/skills/dzc-cli"}
			if reads > 1 {
				info.PathConflict, info.OnPath, info.PathCLI = true, true, "/other/dzc"
			}
			return info, nil
		},
		Register: func(context.Context) (PathResult, error) {
			writes++
			return PathResult{}, context.DeadlineExceeded
		},
		Open: func(_ context.Context, action Action) error {
			opens++
			if action != OpenCLI {
				t.Fatalf("opened wrong guide: %s", action)
			}
			return errors.New("folder unavailable")
		},
	}
	var s Controller
	for _, action := range []Action{Read, Register} {
		request := s.Begin(action)
		if request == nil {
			t.Fatalf("action %s unavailable", action)
		}
		s.Complete(request, Execute(t.Context(), request, ops))
	}
	if reads != 2 || writes != 1 || s.Status() != Conflict || s.Info().PathCLI != "/other/dzc" ||
		s.Notice().Kind != RegistrationFailed || s.Begin(Register) != nil || s.Begin(OpenTheme) != nil {
		t.Fatalf("uncertain registration was not reconciled: reads=%d writes=%d state=%+v", reads, writes, s)
	}
	open := s.Begin(OpenCLI)
	if open == nil || s.Begin(OpenCLI) != nil {
		t.Fatal("guide action was missing or accepted twice")
	}
	s.Complete(open, Execute(t.Context(), open, ops))
	if opens != 1 || s.Notice() != (Notice{Kind: GuideFailed, Detail: "folder unavailable"}) {
		t.Fatalf("guide failure did not reach the view: opens=%d notice=%v", opens, s.Notice())
	}
}
