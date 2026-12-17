package tray

import "proxy-box/internal/brand"

const (
	MenuShowWindow     = 1001
	MenuLaunchAntigrav = 1002
	MenuLaunchCursor   = 1003
	MenuApplyAll       = 1004
	MenuRestoreAll     = 1005
	MenuCheckUpdate    = 1006
	MenuQuit           = 1009

	MenuSysProxy   = 1101
	MenuModeRule   = 1111
	MenuModeGlobal = 1112
	MenuModeDirect = 1113
	MenuNodeBase   = 1300
	MenuNodeLimit  = 30
)

// MenuItem is one row in the tray menu. Children make a submenu.
// Arg is the value passed back with ID when the row is clicked.
type MenuItem struct {
	ID        int
	Label     string
	Arg       string
	Checked   bool
	Separator bool
	Children  []MenuItem
}

// StandardItems is the menu that existed before the proxy controls.
func StandardItems() []MenuItem {
	updateLabel := "检查软件更新"
	if brand.Current().DisableUpdate {
		updateLabel = "关于 Proxy Box"
	}
	return []MenuItem{
		{ID: MenuShowWindow, Label: "打开 " + brand.Current().AppName + " 控制台"},
		{Separator: true},
		{ID: MenuLaunchAntigrav, Label: "免 TUN 代理启动 Antigravity"},
		{ID: MenuLaunchCursor, Label: "免 TUN 代理启动 Cursor"},
		{Separator: true},
		{ID: MenuApplyAll, Label: "一键应用免 TUN 配置"},
		{ID: MenuRestoreAll, Label: "一键还原默认配置"},
		{Separator: true},
		{ID: MenuCheckUpdate, Label: updateLabel},
		{ID: MenuQuit, Label: "彻底退出"},
	}
}

func collectMenuArgs(items []MenuItem, dst map[int]string) {
	for _, item := range items {
		if item.ID != 0 {
			dst[item.ID] = item.Arg
		}
		if len(item.Children) > 0 {
			collectMenuArgs(item.Children, dst)
		}
	}
}
