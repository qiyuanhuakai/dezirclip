// Package profilemove manages the settings flow for relocating a desktop profile.
package profilemove

type Authority struct {
	Instance string
	Epoch    uint64
}

type Read struct{ instance string }

type Selection struct {
	CurrentDirectory string
	authority        Authority
}

type Move struct {
	Directory string
	Authority Authority
}

type View struct {
	Directory      string
	Schema         uint32
	Reading        bool
	ReadFailed     bool
	Busy           bool
	RestartPending bool
}

// Controller is operated on the consumer's presentation thread. The consumer
// runs effects off that thread and returns their results with the original request.
type Controller struct {
	instance   string
	directory  string
	schema     uint32
	readFailed bool
	read       *Read
	selection  *Selection
	move       *Move
	pending    bool
	restarting bool
}

func (c *Controller) View() View {
	return View{
		Directory: c.directory, Schema: c.schema, Reading: c.read != nil, ReadFailed: c.readFailed,
		Busy: c.move != nil || c.restarting, RestartPending: c.pending,
	}
}

func (c *Controller) Locked() bool { return c.move != nil || c.pending }

func (c *Controller) Bind(instance string) {
	if instance == c.instance || c.Locked() {
		return
	}
	*c = Controller{instance: instance}
}

func (c *Controller) Retire() {
	c.read = nil
	c.CancelSelection()
}

func (c *Controller) CancelSelection() { c.selection = nil }

func (c *Controller) BeginRead() *Read {
	if c.instance == "" || c.read != nil || c.Locked() {
		return nil
	}
	c.readFailed = false
	c.read = &Read{instance: c.instance}
	return c.read
}

func (c *Controller) FinishRead(read *Read, directory string, schema uint32, err error) bool {
	if read == nil || c.read != read {
		return false
	}
	c.read = nil
	c.directory, c.schema, c.readFailed = directory, schema, err != nil || directory == ""
	return true
}

func (c *Controller) BeginSelection(authority Authority) *Selection {
	if authority.Instance == "" || authority.Instance != c.instance || c.directory == "" ||
		c.selection != nil || c.Locked() {
		return nil
	}
	c.selection = &Selection{CurrentDirectory: c.directory, authority: authority}
	return c.selection
}

// FinishSelection accepts a confirmed path only while its original authority
// still owns the visible settings. An empty path represents cancellation.
func (c *Controller) FinishSelection(selection *Selection, directory string, current Authority) *Move {
	if selection == nil || c.selection != selection {
		return nil
	}
	c.selection = nil
	if directory == "" || selection.authority != current {
		return nil
	}
	c.read = nil
	c.move = &Move{Directory: directory, Authority: selection.authority}
	return c.move
}

func (c *Controller) FinishMove(move *Move, err error) bool {
	if move == nil || c.move != move {
		return false
	}
	c.move = nil
	if err == nil {
		c.directory, c.pending = move.Directory, true
	}
	return true
}

func (c *Controller) BeginRestart() bool {
	if !c.pending || c.restarting {
		return false
	}
	c.restarting = true
	return true
}

func (c *Controller) RestartFailed() { c.restarting = false }
