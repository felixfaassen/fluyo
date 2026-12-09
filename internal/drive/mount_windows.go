//go:build cmount

package drive

import _ "github.com/rclone/rclone/cmd/cmount" // Windows: WinFsp through cgofuse; build with -tags cmount

func init() { mountMethod = "cmount" }
