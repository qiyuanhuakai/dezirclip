// Package backuprestore owns the selection and confirmation of a backup import.
package backuprestore

type Authority struct {
	HostInstanceID string
	Epoch          uint64
}

type Target struct {
	Path string
	Authority
}

type selectedFile struct {
	target       Target
	started      bool
	finished     bool
	ready        bool
	encrypted    bool
	sourceSHA256 string
}

type Inspection struct {
	file *selectedFile
}

func (i Inspection) Target() Target { return i.file.target }

type Submission struct {
	Target
	Mode         string
	Encrypted    bool
	SourceSHA256 string
}

// Controller is owned by one presentation. Its zero value selects merge mode.
type Controller struct {
	file      *selectedFile
	mode      string
	confirmed bool
}

func (c *Controller) Select(target Target) {
	if target.Path == "" || target.HostInstanceID == "" {
		return
	}
	c.file = &selectedFile{target: target}
	c.confirmed = false
}

func (c *Controller) Path() string {
	if c.file == nil {
		return ""
	}
	return c.file.target.Path
}

func (c *Controller) Mode() string {
	if c.mode == "replace" {
		return c.mode
	}
	return "merge"
}

func (c *Controller) SetMode(mode string) {
	c.mode, c.confirmed = mode, false
}

func (c *Controller) Confirmed() bool { return c.confirmed }

func (c *Controller) SetConfirmed(confirmed bool) {
	c.confirmed = confirmed && c.SourceBound() && c.Mode() == "replace"
}

func (c *Controller) Ready() bool { return c.file != nil && c.file.ready }

func (c *Controller) SourceBound() bool { return c.Ready() && c.file.sourceSHA256 != "" }

func (c *Controller) Invalidate() {
	c.file = nil
	c.confirmed = false
}

func (c *Controller) Encrypted() bool { return c.Ready() && c.file.encrypted }

func (c *Controller) BeginInspection(current Authority) (Inspection, bool) {
	if c.file == nil || c.file.started || c.file.target.Authority != current {
		return Inspection{}, false
	}
	c.file.started = true
	return Inspection{file: c.file}, true
}

func (c *Controller) ResolveInspection(request Inspection, current Authority, encrypted, success bool, sourceSHA256 string) bool {
	file := request.file
	if file == nil || file != c.file || !file.started || file.finished || file.target.Authority != current {
		return false
	}
	file.finished, file.ready, file.encrypted = true, success, encrypted
	file.sourceSHA256 = sourceSHA256
	return true
}

func (c *Controller) CanSubmit() bool {
	return c.Ready() && (c.Mode() != "replace" || (c.SourceBound() && c.confirmed))
}

func (c *Controller) Submission(current Authority) (Submission, bool) {
	if !c.CanSubmit() || c.file.target.Authority != current {
		return Submission{}, false
	}
	return Submission{Target: c.file.target, Mode: c.Mode(), Encrypted: c.Encrypted(), SourceSHA256: c.file.sourceSHA256}, true
}
