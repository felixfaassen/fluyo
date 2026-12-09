package drive

import "time"

// MountConfig is what `fluyo drive mount` mounts.
type MountConfig struct {
	URL string // the drive's WebDAV URL, e.g. http://127.0.0.1:31880/dav/drive/
	// TokenCommand prints a bearer token; rclone runs it at the start and again on a 401.
	TokenCommand []string
	// User and Password sign in with Basic instead (an app password).
	User, Password string
	Mountpoint     string
	CacheDir       string        // empty: rclone's default cache directory
	CacheMaxSize   int64         // bytes the file cache may hold; the oldest unused files go first
	DirCacheTime   time.Duration // how long a listing is trusted before the server is asked again
}
