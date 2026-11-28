// Package characterassets embeds the shared character catalog and previews for
// standalone Go builds.
package characterassets

import (
	"embed"
	"io/fs"
)

//go:embed emoji.json previews
var files embed.FS

// Files returns the catalog, previews and notices embedded in the desktop.
func Files() fs.FS { return files }
