//go:build drivemount

package drive

import (
	"testing"

	rfs "github.com/rclone/rclone/fs"
)

// Without rclone's local backend the VFS cache is silently off and an NFS mount turns read-only.
func TestMountHasCacheBackend(t *testing.T) {
	if _, err := rfs.Find("local"); err != nil {
		t.Fatalf("rclone backend local is not linked in: %v", err)
	}
}
