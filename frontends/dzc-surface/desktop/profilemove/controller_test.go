package profilemove

import (
	"errors"
	"testing"
)

func TestRejectsReadAndConfirmationFromPreviousHostAtSameEpoch(t *testing.T) {
	first := Authority{Instance: "first", Epoch: 3}
	second := Authority{Instance: "second", Epoch: 3}
	var c Controller
	c.Bind(first.Instance)
	if !c.FinishRead(c.BeginRead(), "/first", 3, nil) {
		t.Fatal("first directory was not loaded")
	}
	selection, read := c.BeginSelection(first), c.BeginRead()
	if selection == nil || read == nil {
		t.Fatal("fixture could not start selection and read")
	}
	if c.FinishSelection(selection, "/target", second) != nil {
		t.Fatal("a Host replacement must invalidate confirmation at the same epoch")
	}
	c.Bind(second.Instance)
	next := c.BeginRead()
	if c.FinishRead(read, "/first", 3, nil) || !c.FinishRead(next, "/second", 4, nil) {
		t.Fatal("stale read was accepted or the current read lost its ownership")
	}
	if view := c.View(); view.Directory != "/second" || view.Schema != 4 {
		t.Fatalf("unexpected profile view: %+v", view)
	}
}

func TestCommittedMoveSurvivesSessionRetirementAndRetriesOnlyRestart(t *testing.T) {
	auth := Authority{Instance: "profile", Epoch: 3}
	var c Controller
	c.Bind(auth.Instance)
	c.FinishRead(c.BeginRead(), "/source", 3, nil)
	selection := c.BeginSelection(auth)
	c.CancelSelection()
	if c.FinishSelection(selection, "/rejected", auth) != nil {
		t.Fatal("closing the settings pane must invalidate its confirmation")
	}
	if move := c.FinishSelection(c.BeginSelection(auth), "/rejected", Authority{auth.Instance, auth.Epoch + 1}); move != nil {
		t.Fatal("a privacy epoch change must invalidate confirmation")
	}
	failed := c.FinishSelection(c.BeginSelection(auth), "/rejected", auth)
	if !c.FinishMove(failed, errors.New("directory occupied")) || c.Locked() || c.View().Directory != "/source" {
		t.Fatal("failed move did not keep the original directory usable")
	}
	move := c.FinishSelection(c.BeginSelection(auth), "/target", auth)
	if move == nil || move.Authority != auth || !c.Locked() {
		t.Fatal("confirmed move did not retain the original authority")
	}
	c.Retire()
	if !c.FinishMove(move, nil) || !c.BeginRestart() || c.BeginRestart() {
		t.Fatal("committed move must permit one restart at a time")
	}
	c.RestartFailed()
	if view := c.View(); view.Directory != "/target" || !view.RestartPending || view.Busy {
		t.Fatalf("committed destination or restart state lost: %+v", view)
	}
	if c.BeginSelection(auth) != nil || !c.BeginRestart() || c.FinishMove(move, nil) {
		t.Fatal("recovery must only restart, without accepting another move or receipt")
	}
}
