package drive

import _ "github.com/rclone/rclone/cmd/nfsmount" // macOS: rclone serves NFS locally and the system mounts it, no kernel extension

func init() { mountMethod = "nfsmount" }
