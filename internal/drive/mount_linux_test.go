package drive

import (
	"bytes"
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestMountLinux mounts the drive with FUSE, as `fluyo drive mount` does, against a drive served
// over WebDAV: a 10,000-item folder lists within a second, a file opens with its content, and a
// file written through the mount reaches the server as a version. It needs /dev/fuse and
// fusermount3, so it runs only with FLUYO_MOUNT_TEST=1 (make mount-test, which make check runs).
func TestMountLinux(t *testing.T) {
	if os.Getenv("FLUYO_MOUNT_TEST") != "1" {
		t.Skip("set FLUYO_MOUNT_TEST=1 to mount with FUSE (make mount-test)")
	}
	fusermount, err := exec.LookPath("fusermount3")
	if err != nil {
		if fusermount, err = exec.LookPath("fusermount"); err != nil {
			t.Fatal("the mount test needs FUSE: install fuse3 (fusermount3) and give access to /dev/fuse")
		}
	}

	// The drive, with 10,000 files written on disk before it opens, as an existing folder is.
	dir := t.TempDir()
	big := filepath.Join(dir, "files", "Team", "big")
	if err := os.MkdirAll(big, 0o750); err != nil {
		t.Fatal(err)
	}
	for i := range 10000 {
		if err := os.WriteFile(filepath.Join(big, fmt.Sprintf("file-%05d.txt", i)), fmt.Appendf(nil, "content %d\n", i), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	st := &stalwart{groups: map[string][]string{"anna": {"team"}}}
	st.srv = httptest.NewServer(st)
	t.Cleanup(st.srv.Close)
	d, err := Open(Config{Dir: dir, Server: st.srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if _, err := d.PutFolder(TopFolder{Name: "Team", Groups: []GroupLink{{Group: "team@fluyo.test", Access: Write}}}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(d)
	t.Cleanup(srv.Close)

	// The mount, signed in by a token command as `fluyo drive token` does it.
	mnt := t.TempDir()
	done := make(chan error, 1)
	go func() {
		done <- Mount(context.Background(), MountConfig{
			URL: srv.URL + "/dav/drive/", TokenCommand: []string{"echo", "anna"}, Mountpoint: mnt,
			CacheDir: t.TempDir(), CacheMaxSize: 1 << 30, DirCacheTime: 10 * time.Second,
		})
	}()
	t.Cleanup(func() {
		if out, err := exec.Command(fusermount, "-u", mnt).CombinedOutput(); err != nil { //nolint:gosec // G204: fusermount from PATH, on the test's own mountpoint
			t.Logf("unmount: %v %s", err, out)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Logf("the mount ended: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("the mount did not end after the unmount")
		}
	})
	deadline := time.Now().Add(15 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(mnt, "Team")); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("the mount ended: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("Team did not show on the mount within 15 s")
		}
		time.Sleep(100 * time.Millisecond)
	}

	// D11: a 10,000-item folder lists within a second, cold, with the size and time of each entry.
	start := time.Now()
	es, err := os.ReadDir(filepath.Join(mnt, "Team", "big"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		if _, err := e.Info(); err != nil {
			t.Fatal(err)
		}
	}
	if took := time.Since(start); len(es) != 10000 || took > time.Second {
		t.Fatalf("listed %d entries in %s; want 10000 within 1s", len(es), took)
	}
	t.Logf("listed 10,000 entries in %s", time.Since(start))

	// A file opens with its content.
	b, err := os.ReadFile(filepath.Join(mnt, "Team", "big", "file-04242.txt"))
	if err != nil || string(b) != "content 4242\n" {
		t.Fatalf("read %q, %v", b, err)
	}

	// A file written through the mount reaches the server as a version, and so does a second save.
	p, err := d.As(context.Background(), "Bearer anna")
	if err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(mnt, "Team", "note.txt")
	for i, content := range []string{"first save\n", "second save, longer\n"} {
		if err := os.WriteFile(note, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(30 * time.Second) // rclone uploads a file 5 s after its last change
		for {
			vs, _ := p.Versions("/Team/note.txt")
			if len(vs) == i+1 && vs[i].Size == int64(len(content)) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("save %d: the server has versions %+v", i+1, vs)
			}
			time.Sleep(250 * time.Millisecond)
		}
	}
	got, err := os.ReadFile(filepath.Join(dir, "files", "Team", "note.txt"))
	if err != nil || !bytes.Equal(got, []byte("second save, longer\n")) {
		t.Fatalf("the server holds %q, %v", got, err)
	}
}
