package drive

import (
	"errors"
	"path/filepath"
	"runtime"
	"syscall"

	// Windows: WinFsp through cgofuse, which loads WinFsp's DLL at run time and needs no cgo. rclone
	// compiles the package only with the build tag cmount, which the Makefile's builds carry.
	_ "github.com/rclone/rclone/cmd/cmount"
	"golang.org/x/sys/windows/registry"
)

// winfspHint is the answer on Windows without WinFsp, which the mount needs.
const winfspHint = "the drive mount on Windows needs WinFsp: install it from https://winfsp.dev/rel/ " +
	"(or run winget install WinFsp.WinFsp), then run fluyo drive mount again"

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
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `Software\WinFsp`, registry.QUERY_VALUE|registry.WOW64_32KEY)
	if err != nil {
		return errors.New(winfspHint)
	}
	defer func() { _ = k.Close() }()
	dir, _, err := k.GetStringValue("InstallDir")
	if err != nil {
		return errors.New(winfspHint)
	}
	dll, err := syscall.LoadDLL(filepath.Join(dir, "bin", name))
	if err != nil {
		return errors.New(winfspHint)
	}
	_ = dll.Release()
	return nil
}
