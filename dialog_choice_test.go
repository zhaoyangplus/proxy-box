package main

import "testing"

func TestFileDialogChoiceKeepsWindowsFilters(t *testing.T) {
	title, filter := fileDialogChoice("windows", "app")
	if title == "" || filter.Pattern != "*.exe" {
		t.Fatalf("app %+v %s", filter, title)
	}
	title, filter = fileDialogChoice("windows", "core")
	if filter.Pattern != "*.exe;*.zip" {
		t.Fatalf("core %+v %s", filter, title)
	}
}

func TestFileDialogChoiceAllowsUnixBinaries(t *testing.T) {
	for _, goos := range []string{"darwin", "linux"} {
		_, app := fileDialogChoice(goos, "app")
		_, core := fileDialogChoice(goos, "core")
		if app.Pattern != "*" || core.Pattern != "*" {
			t.Fatalf("%s app %q core %q", goos, app.Pattern, core.Pattern)
		}
	}
}
