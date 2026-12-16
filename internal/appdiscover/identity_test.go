package appdiscover

import (
	"runtime"
	"strings"
	"testing"

	"proxy-box/internal/configstore"
)

func TestSharedWindowsFoldersNeverBecomeAppGroups(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows paths")
	}
	t.Setenv("USERPROFILE", `D:\Profiles\review`)
	for _, path := range []string{
		`C:\Users\review\bin\Editor.exe`,
		`C:\Users\review\resources\app\Editor.exe`,
		`C:\Users\review\AppData\Local\app-2.8\Editor.exe`,
		`C:\Users\review\AppData\Roaming\Editor.exe`,
		`D:\Profiles\review\bin\Editor.exe`,
		`C:\ProgramData\Editor.exe`,
		`\\server\share\bin\Editor.exe`,
	} {
		app, err := FromPath("windows", path)
		if err != nil || app.MatchMode != "name" || app.ExeName != "Editor.exe" {
			t.Errorf("%s: %+v %v", path, app, err)
		}
	}
}

func TestMergeNamedRuleAfterPathBecomesReadable(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows paths")
	}
	const path = `C:\Program Files\Editor\Editor.exe`
	saved := []configstore.AppRouteRule{{ID: "editor", Name: "我的编辑器", MatchMode: "name", ExeName: "EDITOR.exe", Policy: "dedicated", Enabled: true}}
	live := Aggregate("windows", []RawProcess{{Path: path}, {Path: path}, {Name: "Editor.exe"}})
	got := Merge(live, saved)
	if len(got) != 1 || got[0].ID != "editor" || got[0].Name != "我的编辑器" || got[0].ExePath != path || got[0].MatchMode != "name" || got[0].ProcessCount != 3 || !got[0].Running {
		t.Fatalf("merged: %+v", got)
	}
	live = Aggregate("windows", []RawProcess{{Path: path}, {Path: `C:\Program Files\Editor\helper.exe`}})
	got = Merge(live, saved)
	helper := findApp(got, "helper.exe")
	if len(got) != 2 || helper.ProcessCount != 1 || !strings.HasSuffix(helper.ExePath, "helper.exe") || len(helper.Executables) != 1 || findApp(got, "Editor.exe").ProcessCount != 1 {
		t.Fatalf("group mismatch: %+v", got)
	}
}
