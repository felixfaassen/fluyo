package drive

import (
	"testing"

	"github.com/rclone/rclone/cmd/mountlib"
	rfs "github.com/rclone/rclone/fs"
)

// Without rclone's local backend the VFS cache is silently off and an NFS mount turns read-only.
func TestMountHasCacheBackend(t *testing.T) {
	if _, err := rfs.Find("local"); err != nil {
		t.Fatalf("rclone backend local is not linked in: %v", err)
	}
}

// Each platform's mount_*.go names a mount that is linked in; without it fluyo drive mount
// answers that this build cannot mount.
func TestMountMethodLinked(t *testing.T) {
	if _, fn := mountlib.ResolveMountMethod(mountMethod); mountMethod == "" || fn == nil {
		t.Fatalf("mount method %q is not linked in", mountMethod)
	}
}
