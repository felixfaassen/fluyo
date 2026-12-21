//go:build drivemount

package drive

import _ "github.com/rclone/rclone/cmd/mount2" // Linux: FUSE through go-fuse, no cgo

func init() { mountMethod = "mount2" }
