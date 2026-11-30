package desktop

import "testing"

func TestFitWindowScalesAndClamps(t *testing.T) {
	w, h := FitWindow(1180, 780, 96, 1920, 1080)
	if w != 1180 || h != 780 {
		t.Fatalf("100%% %d x %d", w, h)
	}
	w, h = FitWindow(1180, 780, 144, 1920, 1040)
	if w != 1766 || h != 956 {
		t.Fatalf("150%% clamped %d x %d", w, h)
	}
	w, h = FitWindow(1180, 780, 192, 1366, 728)
	if w != 1256 || h != 669 {
		t.Fatalf("200%% on 1366 %d x %d", w, h)
	}
	w, h = FitWindow(1180, 780, 0, 0, 0)
	if w != 1180 || h != 780 {
		t.Fatalf("missing metrics %d x %d", w, h)
	}
}
