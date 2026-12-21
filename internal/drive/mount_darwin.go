//go:build drivemount

package drive

import _ "github.com/rclone/rclone/cmd/nfsmount" // macOS: rclone serves NFS locally and the system mounts it, no kernel extension

func init() {
	mountMethod = "nfsmount"
	// A 1 MB readdir size lists a 10,000-item folder cold in about 0.85 s instead of 2.3 s with
	// the 32 KB default (drive spike); nordirplus made it 9 s.
	mountOptions = []string{"rsize=1048576", "dsize=1048576"}
}
