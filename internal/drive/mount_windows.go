package drive

import (
	"errors"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	// Windows: WinFsp through cgofuse, which loads WinFsp's DLL at run time and needs no cgo. rclone
	// compiles the package only with the build tag cmount, which the Makefile's builds carry.
	_ "github.com/rclone/rclone/cmd/cmount"
)

func init() {
	mountMethod = "cmount"
	mountCheck = winfspInstalled
}

// winfspInstalled finds WinFsp's DLL the way cgofuse does (on the search path, else in WinFsp's
// install directory from the registry), so a missing WinFsp is a hint before the mount starts and
// never cgofuse's panic.
func winfspInstalled() error {
	name := map[string]string{"arm64": "winfsp-a64.dll", "amd64": "winfsp-x64.dll", "386": "winfsp-x86.dll"}[runtime.GOARCH]
	if dll, err := syscall.LoadDLL(name); err == nil {
		_ = dll.Release()
		return nil
	}
	errMissing := errors.New(winfspHint)
	key, _ := syscall.UTF16PtrFromString(`Software\WinFsp`)
	var h syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, key, 0, syscall.KEY_READ|syscall.KEY_WOW64_32KEY, &h) != nil {
		return errMissing
	}
	defer func() { _ = syscall.RegCloseKey(h) }()
	var buf [syscall.MAX_PATH]uint16
	var typ uint32
	size := uint32(len(buf) * 2)
	val, _ := syscall.UTF16PtrFromString("InstallDir")
	if syscall.RegQueryValueEx(h, val, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &size) != nil || typ != syscall.REG_SZ {
		return errMissing
	}
	dll, err := syscall.LoadDLL(filepath.Join(syscall.UTF16ToString(buf[:]), "bin", name))
	if err != nil {
		return errMissing
	}
	_ = dll.Release()
	return nil
}
