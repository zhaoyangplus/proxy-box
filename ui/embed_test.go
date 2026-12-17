package ui

import (
	"io/fs"
	"path"
	"regexp"
	"strings"
	"testing"
)

// A moved asset can exist on disk and still be missing from a packaged app.
func TestEmbeddedPageAssets(t *testing.T) {
	refs := regexp.MustCompile(`(?:src|href)="([^"#]+)"`)
	cssURLs := regexp.MustCompile(`url\(["']?([^"')]+)["']?\)`)
	check := func(from, name string) {
		t.Helper()
		if strings.HasPrefix(name, "#") || strings.HasPrefix(name, "data:") || strings.Contains(name, "://") {
			return
		}
		file := path.Join(path.Dir(from), name)
		if file == "mark.png" {
			if len(Mark()) == 0 {
				t.Errorf("%s references empty active mark", from)
			}
			return
		}
		if _, err := fs.Stat(Files, file); err != nil {
			t.Errorf("%s references missing asset %s", from, file)
		}
	}
	html, err := Files.ReadFile("index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range refs.FindAllSubmatch(html, -1) {
		name := string(ref[1])
		check("index.html", name)
		if path.Ext(name) != ".css" {
			continue
		}
		css, err := Files.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, url := range cssURLs.FindAllSubmatch(css, -1) {
			check(name, string(url[1]))
		}
	}
}
