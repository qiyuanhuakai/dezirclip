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
	finished     bool
	ready        bool
	encrypted    bool
	sourceSHA256 string
	pending      *inspectionAttempt
}

type Inspection struct {
	attempt *inspectionAttempt
}

type inspectionAttempt struct {
	file *selectedFile
}

func (i Inspection) Target() Target { return i.attempt.file.target }

type InspectionResult uint8

const (
	InspectionRetired InspectionResult = iota
	InspectionAccepted
	InspectionSourceChanged
)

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
	if c.file == nil || c.file.finished {
		return Inspection{}, false
	}
	return c.beginInspection(current)
}

// BeginPreview rereads the visible preview of a previously inspected file.
// The original digest and replacement consent remain bound to the same bytes.
func (c *Controller) BeginPreview(current Authority) (Inspection, bool) {
	if !c.SourceBound() || c.Encrypted() {
		return Inspection{}, false
	}
	return c.beginInspection(current)
}

func (c *Controller) beginInspection(current Authority) (Inspection, bool) {
	if c.file.pending != nil || c.file.target.Authority != current {
		return Inspection{}, false
	}
	c.file.pending = &inspectionAttempt{file: c.file}
	return Inspection{attempt: c.file.pending}, true
}

func (c *Controller) ResolveInspection(request Inspection, current Authority, encrypted, success bool, sourceSHA256 string) InspectionResult {
	file := c.file
	if request.attempt == nil || file != request.attempt.file || file.pending != request.attempt || file.target.Authority != current {
		return InspectionRetired
	}
	file.pending = nil
	if file.finished {
		if success && (sourceSHA256 != file.sourceSHA256 || encrypted != file.encrypted) {
			c.Invalidate()
			return InspectionSourceChanged
		}
		return InspectionAccepted
	}
	file.finished, file.ready, file.encrypted = true, success, encrypted
	file.sourceSHA256 = sourceSHA256
	return InspectionAccepted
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
