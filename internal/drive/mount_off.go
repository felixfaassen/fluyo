//go:build !drivemount

package drive

import (
	"context"
	"errors"
)

// Mount without the drivemount tag: rclone (about 12 MB) is not linked in, which keeps the default
// binary within its size budget.
// shortcut: the mount is a separate build, until the drive feature decides between that and a larger budget.
func Mount(context.Context, MountConfig) error {
	return errors.New("this build of fluyo has no drive mount; build it with -tags drivemount, or use the system's own WebDAV mount")
}
