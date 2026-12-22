package drive

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestUploadInParts(t *testing.T) {
	e := newEnv(t)
	anna := e.as("anna")
	part := func(u Upload, offset int64, body string) int64 {
		t.Helper()
		n, err := anna.Part(u, offset, strings.NewReader(body))
		if err != nil {
			t.Fatalf("part %q at %d: %v", body, offset, err)
		}
		return n
	}

	// Another file by the same name and size starts afresh: its id differs.
	first := Upload{Path: "/Team/a.txt", Size: 4, ID: "1700000000000"}
	part(first, 0, "ab")
	if n, _, _ := anna.Received(Upload{Path: "/Team/a.txt", Size: 4, ID: "1700000099999"}); n != 0 {
		t.Errorf("another file by the same name and size: %d bytes arrived, want 0", n)
	}
	if n, _, _ := anna.Received(first); n != 2 {
		t.Errorf("the first file: %d bytes, want 2", n)
	}
	if _, _, err := anna.Received(Upload{Path: "/Team/a.txt", Size: 4, ID: "../x"}); err == nil {
		t.Error("an id with a slash passed")
	}

	// Done: for a while, Received says where the file landed, so a lost answer costs no second upload.
	part(first, 2, "cd")
	put, err := anna.Finish(context.Background(), "Bearer anna", first)
	if err != nil || put.Path != "/Team/a.txt" {
		t.Fatalf("finish: %+v %v", put, err)
	}
	if n, done, _ := anna.Received(first); n != 4 || done == nil || done.Path != "/Team/a.txt" {
		t.Errorf("after the finish: %d %+v", n, done)
	}
	e.now = e.now.Add(doneTTL + 1)
	if n, done, _ := anna.Received(first); n != 0 || done != nil {
		t.Errorf("long after the finish: %d %+v", n, done)
	}

	// The write fails (a folder stands at the path): the parts stay, and the last part may come again.
	if w := e.do("anna", "MKCOL", "/dav/drive/Team/dir", ""); w.Code != http.StatusCreated {
		t.Fatalf("MKCOL: %d", w.Code)
	}
	onto := Upload{Path: "/Team/dir", Size: 3, ID: "7"}
	part(onto, 0, "xyz")
	if _, err := anna.Finish(context.Background(), "Bearer anna", onto); err == nil {
		t.Fatal("a file onto a folder went in place")
	}
	if n, _, _ := anna.Received(onto); n != 3 {
		t.Errorf("after a failed finish: %d bytes kept, want 3", n)
	}
	if n := part(onto, 1, "YZ"); n != 3 {
		t.Errorf("the last part again: %d", n)
	}
	if _, err := anna.Part(onto, 2, strings.NewReader("Z")); err != nil {
		t.Errorf("a part may start earlier once every byte is in: %v", err)
	}
	if n, err := anna.Part(Upload{Path: "/Team/b.txt", Size: 4}, 2, strings.NewReader("cd")); !errors.Is(err, ErrOffset) || n != 0 {
		t.Errorf("a part out of place before every byte is in: %d %v", n, err)
	}
}
