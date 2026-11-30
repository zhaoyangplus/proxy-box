package desktop

// FitWindow converts a logical window size into physical pixels and keeps it
// inside 92% of the monitor work area. dpi is the monitor DPI (96 at 100%).
// A non-positive work size skips that axis. A non-positive dpi is treated as 96.
func FitWindow(logicalW, logicalH, dpi, workW, workH int) (int, int) {
	if logicalW < 1 {
		logicalW = 1
	}
	if logicalH < 1 {
		logicalH = 1
	}
	if dpi < 1 {
		dpi = 96
	}
	w := logicalW * dpi / 96
	h := logicalH * dpi / 96
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	if workW > 0 {
		maxW := workW * 92 / 100
		if maxW < 1 {
			maxW = 1
		}
		if w > maxW {
			w = maxW
		}
	}
	if workH > 0 {
		maxH := workH * 92 / 100
		if maxH < 1 {
			maxH = 1
		}
		if h > maxH {
			h = maxH
		}
	}
	return w, h
}
