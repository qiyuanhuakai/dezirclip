package defaultapps

import (
	"reflect"
	"testing"
)

func TestDefaultApplicationsRetireAndRetryCatalogReads(t *testing.T) {
	var catalog, other Catalog
	stale := catalog.Begin(false)
	if catalog.Begin(false) != nil || other.Complete(stale, Result{}) {
		t.Fatal("a pending request could be duplicated or completed by another catalog")
	}
	catalog.Retire()
	current := catalog.Begin(false)
	if catalog.Complete(stale, Result{}) || catalog.Phase() != Loading {
		t.Fatal("a retired request changed the replacement's loading state")
	}
	installed := []Application{{Name: "Editor", Path: "/apps/editor"}}
	if !catalog.Complete(current, Result{Installed: installed, Defaults: map[string]string{"text": "Text"}}) ||
		catalog.Phase() != Failed {
		t.Fatal("partial results should be available with a retry")
	}
	retry := catalog.Begin(true)
	if !catalog.Complete(retry, Result{Defaults: defaults(), ScanFailed: true}) ||
		catalog.Phase() != Failed || len(catalog.Row("text", "", "", "", "").Choices) != 2 {
		t.Fatal("failure in the other source dropped an already available application")
	}
	if !catalog.Complete(catalog.Begin(true), Result{Defaults: defaults()}) || catalog.Phase() != Ready ||
		len(catalog.Row("text", "", "", "", "").Choices) != 1 || catalog.Begin(false) != nil {
		t.Fatal("a successful empty scan should replace the list and settle the catalog")
	}
}

func TestDefaultApplicationsProjectChoicesWithoutRenderer(t *testing.T) {
	var catalog Catalog
	const first = `C:\Tools\Editor.EXE`
	const second = "/usr/bin/editor"
	const unknown = `C:\Other\Viewer.exe`
	catalog.Complete(catalog.Begin(false), Result{Installed: []Application{
		{Path: first}, {Name: "editor", Path: second}, {Name: "Duplicate path", Path: first}, {Name: "Missing path"},
	}, Defaults: defaults()})
	row := catalog.Row("code", unknown, first, "Default", "Same as text")
	if row.SavedName != "Viewer" || !reflect.DeepEqual(row.Choices, []Choice{
		{Label: "Same as text (Editor)"},
		{Value: first, Label: "Editor (" + first + ")"},
		{Value: second, Label: "editor (" + second + ")"},
		{Value: unknown, Label: "Viewer"},
	}) {
		t.Fatalf("unexpected app choices: %+v", row)
	}
	if option := catalog.Row("code", "", "", "Default", "Same as text").Choices[0]; option != (Choice{Label: "Default (System Editor)"}) {
		t.Fatalf("the system option should remain selectable independently: %+v", option)
	}
}

func defaults() map[string]string {
	return map[string]string{"text": "", "rich_text": "", "image": "", "video": "", "code": "System Editor", "url": ""}
}
