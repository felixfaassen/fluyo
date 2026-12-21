//go:build drivemount && cmount

package drive

import _ "github.com/rclone/rclone/cmd/cmount" // Windows: WinFsp through cgofuse; build with -tags drivemount,cmount

func init() { mountMethod = "cmount" }
