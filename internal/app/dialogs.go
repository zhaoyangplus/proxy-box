package app

import (
	"errors"
	"runtime"

	"proxy-box/internal/desktop"
)

func showMessageBox(title, text string, style uintptr) {
	desktop.Alert(title, text, style&0xF0 == 0x10)
}

func openFileDialogExe() string {
	title, filter := fileDialogChoice(runtime.GOOS, "app")
	return browseFile(title, filter)
}

func openFileDialogCore() string {
	title, filter := fileDialogChoice(runtime.GOOS, "core")
	return browseFile(title, filter)
}

func fileDialogChoice(goos, kind string) (string, desktop.FileFilter) {
	if goos == "windows" {
		if kind == "core" {
			return "选择 mihomo.exe 或 zip 压缩包", desktop.FileFilter{
				Name:    "内核文件 (*.exe;*.zip)",
				Pattern: "*.exe;*.zip",
			}
		}
		return "选择应用程序可执行文件 (.exe)", desktop.FileFilter{
			Name:    "可执行程序 (*.exe)",
			Pattern: "*.exe",
		}
	}
	if kind == "core" {
		return "选择 mihomo、.gz 或 .zip", desktop.FileFilter{Name: "所有文件", Pattern: "*"}
	}
	return "选择应用程序", desktop.FileFilter{Name: "所有文件", Pattern: "*"}
}

func browseFile(title string, filter desktop.FileFilter) string {
	path, err := desktop.Browse(title, []desktop.FileFilter{filter})
	if err != nil {
		if errors.Is(err, desktop.ErrManualPath) {
			showMessageBox("选择文件", "当前为浏览器模式，请手动粘贴路径。", 0x30)
		}
		return ""
	}
	return path
}
