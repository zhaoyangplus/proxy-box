package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

const maxUpdateBytes = 512 << 20

var (
	errELFMagic   = errors.New("下载文件不是有效的 Linux 可执行程序（ELF 文件头校验失败）")
	errMachOMagic = errors.New("下载文件不是有效的 macOS 可执行程序（Mach-O 文件头校验失败）")
)

func releaseAssetNames(goos, goarch string) []string {
	switch goos + "/" + goarch {
	case "windows/amd64":
		return []string{"ProxyBox-windows-amd64.exe", DefaultAssetName}
	case "windows/arm64":
		return []string{"ProxyBox-windows-arm64.exe"}
	case "darwin/amd64":
		return []string{"ProxyBox-darwin-amd64.zip"}
	case "darwin/arm64":
		return []string{"ProxyBox-darwin-arm64.zip"}
	case "linux/amd64":
		return []string{"ProxyBox-linux-amd64.tar.gz"}
	case "linux/arm64":
		return []string{"ProxyBox-linux-arm64.tar.gz"}
	default:
		return nil
	}
}

func selectReleaseAsset(assets []ghAsset, names []string) ghAsset {
	for _, name := range names {
		want := strings.ToLower(strings.TrimSpace(name))
		if want == "" {
			continue
		}
		for _, asset := range assets {
			if strings.ToLower(strings.TrimSpace(asset.Name)) == want {
				return asset
			}
		}
	}
	return ghAsset{}
}

func checkDownloadSize(size, expectedSize int64) error {
	if size < 64 {
		return fmt.Errorf("下载文件异常过小（%d 字节），已中止更新", size)
	}
	if expectedSize > 0 && size != expectedSize {
		return fmt.Errorf("下载文件大小不匹配（预期 %d 字节，实际 %d 字节），请重试", expectedSize, size)
	}
	return nil
}

func rejectBadDigest(sum, want []byte) error {
	if subtle.ConstantTimeCompare(sum, want) != 1 {
		return errors.New("下载文件的 SHA-256 与发布摘要不一致，已中止更新")
	}
	return nil
}

func checkELF(data []byte, arch string) error {
	if len(data) < 64 || data[0] != 0x7f || data[1] != 'E' || data[2] != 'L' || data[3] != 'F' {
		return errELFMagic
	}
	if data[4] != 2 || data[5] != 1 {
		return errors.New("下载文件的 ELF 架构不匹配")
	}
	machine := binary.LittleEndian.Uint16(data[18:20])
	want, err := elfMachine(arch)
	if err != nil {
		return err
	}
	if machine != want {
		return fmt.Errorf("下载文件的 ELF 架构不匹配（e_machine=0x%X）", machine)
	}
	return nil
}

func elfMachine(arch string) (uint16, error) {
	switch arch {
	case "amd64":
		return 0x3E, nil
	case "arm64":
		return 0xB7, nil
	default:
		return 0, fmt.Errorf("不支持的 Linux 架构 %s", arch)
	}
}

func checkMachO(data []byte, arch string) error {
	if len(data) < 8 {
		return errMachOMagic
	}
	magic := binary.LittleEndian.Uint32(data[:4])
	switch magic {
	case 0xFEEDFACF:
		if len(data) < 32 {
			return errMachOMagic
		}
		return matchMachCPU(binary.LittleEndian.Uint32(data[4:8]), arch)
	case 0xCFFAEDFE:
		if len(data) < 32 {
			return errMachOMagic
		}
		return matchMachCPU(binary.BigEndian.Uint32(data[4:8]), arch)
	}
	switch binary.BigEndian.Uint32(data[:4]) {
	case 0xCAFEBABE:
		return matchFat(data, arch, binary.BigEndian)
	case 0xBEBAFECA:
		return matchFat(data, arch, binary.LittleEndian)
	default:
		return errMachOMagic
	}
}

func matchMachCPU(cpu uint32, arch string) error {
	want, err := machCPU(arch)
	if err != nil {
		return err
	}
	if cpu != want {
		return fmt.Errorf("下载文件的 Mach-O 架构不匹配（cputype=0x%X）", cpu)
	}
	return nil
}

func machCPU(arch string) (uint32, error) {
	switch arch {
	case "amd64":
		return 0x01000007, nil
	case "arm64":
		return 0x0100000C, nil
	default:
		return 0, fmt.Errorf("不支持的 macOS 架构 %s", arch)
	}
}

func matchFat(data []byte, arch string, order binary.ByteOrder) error {
	if len(data) < 8 {
		return errMachOMagic
	}
	n := order.Uint32(data[4:8])
	if n == 0 || n > 16 {
		return errMachOMagic
	}
	want, err := machCPU(arch)
	if err != nil {
		return err
	}
	if len(data) < 8+int(n)*20 {
		return errMachOMagic
	}
	for i := uint32(0); i < n; i++ {
		off := 8 + int(i)*20
		if order.Uint32(data[off:off+4]) == want {
			return nil
		}
	}
	return fmt.Errorf("下载文件的 Mach-O 架构不匹配（cputype 不含 0x%X）", want)
}

func safeRel(name string) (string, error) {
	name = strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(name, "/") || (len(name) >= 2 && name[1] == ':') {
		return "", errors.New("更新包包含不安全路径")
	}
	clean := path.Clean(name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errors.New("更新包包含不安全路径")
	}
	return clean, nil
}

func readLimited(r io.Reader) ([]byte, error) {
	buf, err := io.ReadAll(io.LimitReader(r, maxUpdateBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(buf)) > maxUpdateBytes {
		return nil, errors.New("更新包过大")
	}
	return buf, nil
}

func extractProxyBoxELF(archivePath, arch string) ([]byte, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, errors.New("下载文件不是有效的 Linux 更新包（gzip 校验失败）")
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("读取更新包失败: %w", err)
		}
		rel, err := safeRel(hdr.Name)
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}
		if path.Base(rel) != "ProxyBox" {
			continue
		}
		data, err := readLimited(tr)
		if err != nil {
			return nil, err
		}
		if err := checkELF(data, arch); err != nil {
			return nil, err
		}
		return data, nil
	}
	return nil, errors.New("更新包中未找到 ProxyBox 可执行文件")
}

func applyLinux(exePath, archivePath string, expectedSize int64, sum, want []byte) error {
	info, err := os.Stat(archivePath)
	if err != nil {
		return fmt.Errorf("校验更新文件失败: %w", err)
	}
	if err := checkDownloadSize(info.Size(), expectedSize); err != nil {
		return err
	}
	if err := rejectBadDigest(sum, want); err != nil {
		return err
	}
	data, err := extractProxyBoxELF(archivePath, runtime.GOARCH)
	if err != nil {
		return err
	}
	if err := replaceLinuxBinary(exePath, data); err != nil {
		return err
	}
	_ = os.Remove(archivePath)
	return nil
}

func replaceLinuxBinary(exePath string, data []byte) error {
	staged := exePath + ".next"
	f, err := os.OpenFile(staged, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return fmt.Errorf("写入新版本程序失败: %w", err)
	}
	_, werr := f.Write(data)
	serr := f.Sync()
	cerr := f.Close()
	if werr != nil {
		_ = os.Remove(staged)
		return fmt.Errorf("写入新版本程序失败: %w", werr)
	}
	if serr != nil {
		_ = os.Remove(staged)
		return fmt.Errorf("落盘校验失败: %w", serr)
	}
	if cerr != nil {
		_ = os.Remove(staged)
		return cerr
	}
	if err := os.Chmod(staged, 0755); err != nil {
		_ = os.Remove(staged)
		return fmt.Errorf("设置可执行权限失败: %w", err)
	}
	if err := os.Rename(staged, exePath); err != nil {
		_ = os.Remove(staged)
		return fmt.Errorf("替换可执行文件失败: %w", err)
	}
	return nil
}

func extractProxyBoxApp(zipPath, arch string) (string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", errors.New("下载文件不是有效的 macOS 更新包（zip 校验失败）")
	}
	defer zr.Close()
	tmp, err := os.MkdirTemp("", "proxybox-app-*")
	if err != nil {
		return "", err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(tmp)
		}
	}()
	var main []byte
	for _, f := range zr.File {
		rel, err := safeRel(f.Name)
		if err != nil {
			return "", err
		}
		appRel, keep := normalizeAppPath(rel)
		if !keep {
			continue
		}
		dest := filepath.Join(tmp, filepath.FromSlash(appRel))
		if !pathWithin(tmp, dest) {
			return "", errors.New("更新包包含不安全路径")
		}
		if f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/") {
			if err := os.MkdirAll(dest, 0755); err != nil {
				return "", err
			}
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("更新包包含不支持的符号链接: %s", rel)
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return "", err
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		data, rerr := readLimited(rc)
		cerr := rc.Close()
		if rerr != nil {
			return "", rerr
		}
		if cerr != nil {
			return "", cerr
		}
		mode := f.Mode().Perm()
		if mode == 0 {
			mode = 0644
		}
		if isAppMainBinary(appRel) {
			mode = 0755
			main = append([]byte(nil), data...)
		}
		if err := os.WriteFile(dest, data, mode); err != nil {
			return "", err
		}
	}
	if main == nil {
		return "", errors.New("更新包中未找到 ProxyBox.app 主程序")
	}
	if err := checkMachO(main, arch); err != nil {
		return "", err
	}
	ok = true
	return tmp, nil
}

func normalizeAppPath(rel string) (string, bool) {
	lower := strings.ToLower(rel)
	const marker = "proxybox.app"
	if lower == marker {
		return "ProxyBox.app", true
	}
	needle := marker + "/"
	idx := strings.Index(lower, needle)
	if idx < 0 {
		return "", false
	}
	return "ProxyBox.app/" + rel[idx+len(needle):], true
}

func isAppMainBinary(rel string) bool {
	return strings.EqualFold(rel, "ProxyBox.app/Contents/MacOS/ProxyBox")
}

func pathWithin(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func applyDarwin(exePath, zipPath string, expectedSize int64, sum, want []byte) error {
	info, err := os.Stat(zipPath)
	if err != nil {
		return fmt.Errorf("校验更新文件失败: %w", err)
	}
	if err := checkDownloadSize(info.Size(), expectedSize); err != nil {
		return err
	}
	if err := rejectBadDigest(sum, want); err != nil {
		return err
	}
	tmp, err := extractProxyBoxApp(zipPath, runtime.GOARCH)
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	dest := bundlePath(exePath)
	if dest == "" {
		return errors.New("未找到可替换的 ProxyBox.app，请前往 GitHub Releases 页面手动下载并替换")
	}
	if st, err := os.Stat(dest); err != nil || !st.IsDir() {
		return fmt.Errorf("未找到可替换的 ProxyBox.app（%s），请前往 GitHub Releases 页面手动下载并替换", dest)
	}
	if err := replaceAppDir(dest, filepath.Join(tmp, "ProxyBox.app")); err != nil {
		return err
	}
	_ = os.Remove(zipPath)
	return nil
}

func appNotWritableError(appPath string) error {
	if dirWritable(appPath) && dirWritable(filepath.Dir(appPath)) {
		return nil
	}
	return fmt.Errorf("当前 ProxyBox.app 目录不可写（%s），无法自动替换。请前往 GitHub Releases 页面手动下载新版本并手动替换", appPath)
}

func dirWritable(dir string) bool {
	probe, err := os.CreateTemp(dir, ".proxybox-write-*")
	if err != nil {
		return false
	}
	name := probe.Name()
	_ = probe.Close()
	return os.Remove(name) == nil
}

func replaceAppDir(destApp, srcApp string) error {
	if err := appNotWritableError(destApp); err != nil {
		return err
	}
	staged := destApp + ".new"
	backup := destApp + ".old"
	_ = os.RemoveAll(staged)
	if err := copyTree(srcApp, staged); err != nil {
		_ = os.RemoveAll(staged)
		return fmt.Errorf("准备新版本 ProxyBox.app 失败: %w", err)
	}
	_ = os.RemoveAll(backup)
	if err := os.Rename(destApp, backup); err != nil {
		_ = os.RemoveAll(staged)
		return fmt.Errorf("备份当前 ProxyBox.app 失败: %w", err)
	}
	if err := os.Rename(staged, destApp); err != nil {
		_ = os.Rename(backup, destApp)
		_ = os.RemoveAll(staged)
		return fmt.Errorf("写入新版本 ProxyBox.app 失败: %w", err)
	}
	return nil
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(name string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, name)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("更新包包含不支持的文件: %s", rel)
		}
		return copyFile(name, target, info.Mode().Perm())
	})
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, werr := io.Copy(out, in)
	cerr := out.Close()
	if werr != nil {
		return werr
	}
	if cerr != nil {
		return cerr
	}
	return os.Chmod(dst, mode)
}

func bundlePath(exePath string) string {
	clean := filepath.Clean(exePath)
	sep := byte(filepath.Separator)
	for i := 0; i+4 <= len(clean); i++ {
		if !strings.EqualFold(clean[i:i+4], ".app") {
			continue
		}
		end := i + 4
		if end == len(clean) || clean[end] == sep {
			return clean[:end]
		}
	}
	return ""
}
