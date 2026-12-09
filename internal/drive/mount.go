package drive

import (
	"context"
	"errors"
	"time"

	_ "github.com/rclone/rclone/backend/local" // the VFS file cache stores its data through the local backend
	"github.com/rclone/rclone/backend/webdav"
	"github.com/rclone/rclone/cmd/mountlib"
	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config"
	"github.com/rclone/rclone/fs/config/configmap"
	"github.com/rclone/rclone/fs/config/obscure"
	"github.com/rclone/rclone/vfs/vfscommon"
)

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

// mountMethod is the rclone mount implementation this platform uses (mount_*.go); empty: none.
// mountOptions are the -o options it passes to the system's mount.
var (
	mountMethod  string
	mountOptions []string
)

// Mount mounts the drive with rclone and blocks until it is unmounted (Ctrl-C unmounts).
func Mount(ctx context.Context, c MountConfig) error {
	_, mountFn := mountlib.ResolveMountMethod(mountMethod)
	if mountMethod == "" || mountFn == nil {
		return errors.New("this build of fluyo cannot mount on this system; use the system's own WebDAV mount")
	}
	if c.CacheDir != "" {
		if err := config.SetCacheDir(c.CacheDir); err != nil {
			return err
		}
	}
	m := configmap.Simple{"url": c.URL, "vendor": "other"}
	switch {
	case len(c.TokenCommand) > 0:
		m["bearer_token_command"] = fs.SpaceSepList(c.TokenCommand).String()
	case c.User != "":
		m["user"], m["pass"] = c.User, obscure.MustObscure(c.Password)
	default:
		return errors.New("drive mount: no credentials")
	}
	f, err := webdav.NewFs(ctx, "fluyo", "", m)
	if err != nil {
		return err
	}
	vfsOpt := vfscommon.Opt
	vfsOpt.CacheMode = vfscommon.CacheModeFull
	vfsOpt.CacheMaxSize = fs.SizeSuffix(c.CacheMaxSize)
	vfsOpt.CachePollInterval = fs.Duration(10 * time.Second)
	vfsOpt.DirCacheTime = fs.Duration(c.DirCacheTime)
	mountOpt := mountlib.Opt
	mountOpt.VolumeName = "Fluyo"
	mountOpt.NoAppleDouble, mountOpt.NoAppleXattr = true, true
	mountOpt.ExtraOptions = append(mountOpt.ExtraOptions, mountOptions...)
	mnt := mountlib.NewMountPoint(mountFn, c.Mountpoint, f, &mountOpt, &vfsOpt)
	if _, err := mnt.Mount(); err != nil {
		return err
	}
	return mnt.Wait()
}
