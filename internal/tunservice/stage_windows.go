package tunservice

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// After a core is killed, Windows can briefly keep the staged image busy
// (for example while a filter driver or scanner releases its handle). Give
// the final path removal a short bounded retry before releasing the pinned
// parents, so a transient sharing violation does not leak the stage.
const stageRemoveTimeout = 2 * time.Second

const candidateOpenFlags = os.O_RDONLY

func createCoreStage() (string, *os.File, func(), error) {
	sid := currentSID()
	if sid == "" {
		return "", nil, nil, errors.New("no Windows account SID for staging")
	}
	const systemSID = "S-1-5-18"
	privileged := sid == systemSID || windows.GetCurrentProcessToken().IsElevated()
	base := os.TempDir()
	if privileged {
		// The service/administrator branch does not trust a user-supplied
		// TEMP/TMP or the shared Windows Temp directory.
		var err error
		base, err = windows.GetSystemWindowsDirectory()
		if err != nil {
			return "", nil, nil, err
		}
	}
	base, err := filepath.EvalSymlinks(base)
	if err != nil {
		return "", nil, nil, err
	}
	parent, releaseParents, err := lockStageParents(base)
	if err != nil {
		return "", nil, nil, err
	}
	keep := false
	defer func() {
		if !keep {
			releaseParents()
		}
	}()

	dirSD, err := windowsStageDescriptor(sid, privileged, true)
	if err != nil {
		return "", nil, nil, err
	}
	fileSD, err := windowsStageDescriptor(sid, privileged, false)
	if err != nil {
		return "", nil, nil, err
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", nil, nil, err
	}
	name := "proxy-box-tun-" + hex.EncodeToString(nonce[:])
	dir, err := createLockedStageDir(parent, name, dirSD)
	if err != nil {
		return "", nil, nil, err
	}
	path := filepath.Join(base, name, BinaryName())
	file, err := createStageFile(path, fileSD)
	if err != nil {
		removeLockedStageDir(dir)
		return "", nil, nil, err
	}
	keep = true
	return path, file, func() {
		// Do not remove the directory by name or recurse.
		for deadline := time.Now().Add(stageRemoveTimeout); ; {
			err := os.Remove(path)
			if err == nil || errors.Is(err, os.ErrNotExist) || time.Now().After(deadline) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		removeLockedStageDir(dir)
		releaseParents()
	}, nil
}

func windowsStageDescriptor(sid string, privileged, directory bool) (*windows.SECURITY_DESCRIPTOR, error) {
	owner := sid
	if privileged && sid != "S-1-5-18" {
		// Do not grant a split-token administrator's unelevated token access
		// via its user SID or implicit Windows owner rights.
		owner = "BA"
	}
	flags := ""
	if directory {
		flags = "OICI"
	}
	dacl := "(A;" + flags + ";FA;;;SY)(A;" + flags + ";FA;;;BA)"
	if !privileged {
		dacl += "(A;" + flags + ";FA;;;" + sid + ")"
	}
	return windows.SecurityDescriptorFromString("O:" + owner + "D:P" + dacl)
}

// Pin the exact, resolved directory chain used by CreateProcess. Open each
// component without following reparse points and deny shared writes/deletes.
// This is required even with a private DACL: a parent can grant DELETE_CHILD.
func lockStageParents(base string) (windows.Handle, func(), error) {
	volume := filepath.VolumeName(base)
	if !filepath.IsAbs(base) || len(volume) != 2 || volume[1] != ':' {
		return 0, nil, errors.New("staging requires a local Windows drive")
	}
	root := volume + `\`
	rootPtr, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return 0, nil, err
	}
	if windows.GetDriveType(rootPtr) != windows.DRIVE_FIXED {
		return 0, nil, errors.New("staging requires a fixed Windows drive")
	}
	var handles []windows.Handle
	release := func() {
		for i := len(handles) - 1; i >= 0; i-- {
			_ = windows.CloseHandle(handles[i])
		}
	}
	path := root
	for _, part := range append([]string{""}, strings.Split(strings.TrimPrefix(base, root), `\`)...) {
		if part == "" && len(handles) != 0 {
			continue
		}
		path = filepath.Join(path, part)
		h, err := openLockedStagePath(path, true)
		if err != nil {
			release()
			return 0, nil, err
		}
		handles = append(handles, h)
	}
	parent := handles[len(handles)-1]
	var flags uint32
	if err := windows.GetVolumeInformationByHandle(parent, nil, 0, nil, nil, &flags, nil, 0); err != nil {
		release()
		return 0, nil, err
	}
	if flags&windows.FILE_PERSISTENT_ACLS == 0 {
		release()
		return 0, nil, errors.New("staging requires a filesystem with persistent ACLs")
	}
	return parent, release, nil
}

func openLockedStagePath(path string, directory bool) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	access := uint32(windows.GENERIC_READ)
	flags := uint32(windows.FILE_FLAG_OPEN_REPARSE_POINT)
	if directory {
		// Attribute-only handles do not enforce share modes; request traverse.
		access = windows.FILE_TRAVERSE | windows.FILE_READ_ATTRIBUTES
		flags |= windows.FILE_FLAG_BACKUP_SEMANTICS
	}
	h, err := windows.CreateFile(name, access, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, flags, 0)
	if err != nil {
		return 0, &os.PathError{Op: "lock TUN staging path", Path: path, Err: err}
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		_ = windows.CloseHandle(h)
		return 0, err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || (info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != directory {
		_ = windows.CloseHandle(h)
		return 0, fmt.Errorf("unexpected file type for staging path %q", path)
	}
	return h, nil
}

func createLockedStageDir(parent windows.Handle, name string, sd *windows.SECURITY_DESCRIPTOR) (windows.Handle, error) {
	objectName, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return 0, err
	}
	oa := windows.OBJECT_ATTRIBUTES{
		RootDirectory:      parent,
		ObjectName:         objectName,
		Attributes:         windows.OBJ_CASE_INSENSITIVE | windows.OBJ_DONT_REPARSE,
		SecurityDescriptor: sd,
	}
	oa.Length = uint32(unsafe.Sizeof(oa))
	var h windows.Handle
	// Atomically create and lock the directory with its protected DACL in
	// place. There is no create-then-restrict or create-then-lock gap.
	err = windows.NtCreateFile(&h, windows.FILE_GENERIC_READ|windows.DELETE, &oa, &windows.IO_STATUS_BLOCK{}, nil,
		0, windows.FILE_SHARE_READ, windows.FILE_CREATE, windows.FILE_DIRECTORY_FILE|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	return h, err
}

func removeLockedStageDir(dir windows.Handle) {
	dispose := byte(1)
	_ = windows.SetFileInformationByHandle(dir, windows.FileDispositionInfo, &dispose, 1)
	_ = windows.CloseHandle(dir)
}

func createStageFile(path string, sd *windows.SECURITY_DESCRIPTOR) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	h, err := windows.CreateFile(name, windows.GENERIC_WRITE, windows.FILE_SHARE_READ, &sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "create TUN staging file", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

func openStagedCore(path string) (*os.File, error) {
	h, err := openLockedStagePath(path, false)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}
