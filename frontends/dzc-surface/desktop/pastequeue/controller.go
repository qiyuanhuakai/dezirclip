// Package pastequeue owns queue reads and conditional clears for a desktop view.
package pastequeue

import (
	"strconv"
	"strings"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type Controller struct {
	owner       protocol.LibraryStateParams
	revision    string
	generation  uint64
	reading     *Read
	clearing    *Clear
	count       uint32
	failed      bool
	clearFailed bool
}

type Read struct {
	Params     protocol.LibraryStateParams
	generation uint64
}

type Clear struct {
	Params protocol.QueueReplaceParams
}

type View struct {
	Count       uint32
	NeedsRead   bool
	CanClear    bool
	Failed      bool
	Clearing    bool
	ClearFailed bool
}

func (c *Controller) View() View {
	return View{
		Count: c.count, NeedsRead: c.revision == "" && c.reading == nil && c.clearing == nil && !c.failed,
		CanClear: c.revision != "" && c.count != 0 && c.clearing == nil, Failed: c.failed,
		Clearing: c.clearing != nil, ClearFailed: c.clearFailed,
	}
}

func (c *Controller) Bind(state protocol.RuntimeState) {
	owner := protocol.LibraryStateParams{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch}
	if owner != c.owner {
		*c = Controller{owner: owner}
	}
}

func (c *Controller) Invalidate() {
	c.generation++
	c.revision, c.failed = "", false
}

func (c *Controller) Observe(status string) bool {
	value, matches := strings.CutPrefix(status, "paste_queue_changed:")
	if !matches {
		return false
	}
	count, err := strconv.ParseUint(value, 10, 32)
	if err != nil || count > 32768 {
		return false
	}
	c.Invalidate()
	c.count = uint32(count)
	if count == 0 {
		c.clearFailed = false
	}
	return true
}

func (c *Controller) BeginRead() *Read {
	if c.owner.ServiceInstanceId == "" || c.reading != nil || c.clearing != nil {
		return nil
	}
	c.failed = false
	c.reading = &Read{Params: c.owner, generation: c.generation}
	return c.reading
}

func (c *Controller) FinishRead(read *Read, status protocol.QueueStatus, err error) bool {
	if read == nil || c.reading != read {
		return false
	}
	c.reading = nil
	if read.generation == c.generation {
		c.failed = err != nil
		if err == nil {
			c.count, c.revision = status.Count, status.Revision
			if c.count == 0 {
				c.clearFailed = false
			}
		}
	}
	return true
}

func (c *Controller) BeginClear() *Clear {
	if !c.View().CanClear {
		return nil
	}
	revision := c.revision
	c.clearFailed = false
	c.clearing = &Clear{Params: protocol.QueueReplaceParams{
		ServiceInstanceId: c.owner.ServiceInstanceId, ExpectedEpoch: c.owner.ExpectedEpoch,
		ExpectedRevision: &revision, Ids: []int64{},
	}}
	return c.clearing
}

func (c *Controller) FinishClear(clear *Clear, err error) bool {
	if clear == nil || clear != c.clearing {
		return false
	}
	c.clearing = nil
	c.clearFailed = err != nil
	c.Invalidate()
	return true
}
