package mail

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"
)

func storyIDs(l []Story) []string {
	out := []string{}
	for _, s := range l {
		out = append(out, s.ID)
	}
	return out
}

func TestUpdateStoriesPagesAndStores(t *testing.T) {
	ctx := context.Background()
	f := updates()
	store := &StoryStore{Dir: t.TempDir()}
	m := f.serve(t).WithStories(store)
	all, err := m.UpdateStories(ctx, Page{Limit: 10}, "https://fluyo.test/api/v1/mail/messages/")
	if err != nil || !slices.Equal(storyIDs(all), []string{"u3.0", "u2.0", "u1.0"}) {
		t.Fatalf("stories: %v %v", err, storyIDs(all))
	}
	if s := all[0]; !s.Whole || s.Title != "Subject u3" || s.Lead != "" || s.Text != "" || !s.Unread || s.Sender.Email != "news@pakhuis.example" {
		t.Errorf("an HTML update without headings is one whole story without its text in the list: %+v", s)
	}
	if s := all[1]; !s.Plain || s.Picture != nil || s.Images != ImagesNone {
		t.Errorf("a plain update: %+v", s)
	}
	page, err := m.UpdateStories(ctx, Page{Offset: 1, Limit: 1}, "")
	if err != nil || !slices.Equal(storyIDs(page), []string{"u2.0"}) {
		t.Errorf("offset counts stories: %v %v", err, storyIDs(page))
	}
	if sp, ok := store.Get(m.acct, "u3"); !ok || len(sp.Stories) != 1 {
		t.Errorf("the split is stored: %v %+v", ok, sp)
	}
	// A split of other rules is split again.
	if err := store.Put(m.acct, "u1", Split{Version: SplitVersion - 1, Stories: []SplitStory{{Title: "old"}}}); err != nil {
		t.Fatal(err)
	}
	one, err := m.Stories(ctx, "u1", "")
	if err != nil || len(one) != 1 || one[0].Title != "Subject u1" || one[0].Text != "<p>Five experiments</p>" {
		t.Errorf("stories of one message, with text: %v %+v", err, one)
	}
	if _, err := m.Stories(ctx, "nope", ""); err == nil {
		t.Error("a message that is not there")
	}
}

func TestUpdateStoriesFetchesMissesOnceAndLeavesOutHiddenSenders(t *testing.T) {
	ctx := context.Background()
	f := updates()
	m := f.serve(t).WithStories(&StoryStore{Dir: t.TempDir()})
	if err := m.ensure(ctx); err != nil {
		t.Fatal(err)
	}
	f.calls = nil
	if all, err := m.UpdateStories(ctx, Page{Limit: 10}, ""); err != nil || len(all) != 3 {
		t.Fatalf("stories: %v %v", err, storyIDs(all))
	}
	gets := 0
	for _, c := range f.calls {
		if c == "Email/get" {
			gets++
		}
	}
	// The page, the heads, one for the bodies of all three misses, and the empty page that ends it.
	if gets != 4 {
		t.Errorf("Email/get calls: %d, want 4 (%v)", gets, f.calls)
	}

	m = f.serve(t).WithStories(&StoryStore{Dir: t.TempDir()})
	if err := m.Hide(ctx, "lab@stadslab.example", true); err != nil {
		t.Fatal(err)
	}
	// u2 is new and the index has not seen its sender yet, so the query lets it through.
	f.unindexed = "u2"
	got, err := m.UpdateStories(ctx, Page{Limit: 10}, "")
	if err != nil || !slices.Equal(storyIDs(got), []string{"u3.0"}) {
		t.Errorf("a hidden sender's mail that slipped past the filter: %v %v", err, storyIDs(got))
	}
}

func TestSplitNewStoresRecentUpdates(t *testing.T) {
	ctx := context.Background()
	f := updates()
	store := &StoryStore{Dir: t.TempDir()}
	m := f.serve(t).WithStories(store)
	n, err := m.SplitNew(ctx, time.Date(2026, 12, 4, 7, 30, 0, 0, time.UTC), nil)
	if err != nil || n != 2 {
		t.Fatalf("split %d, %v; want the two after 7:30", n, err)
	}
	if _, ok := store.Get(m.acct, "u1"); ok {
		t.Error("u1 arrived before since")
	}
	if n, _ := m.SplitNew(ctx, time.Time{}, nil); n != 1 {
		t.Errorf("a second run splits only what is not stored yet, got %d", n)
	}
	if n, err := f.serve(t).SplitNew(ctx, time.Time{}, nil); n != 0 || err != nil {
		t.Errorf("without a store nothing is split: %d %v", n, err)
	}
}

func TestStoryStoreRefusesOddIDs(t *testing.T) {
	s := &StoryStore{Dir: t.TempDir()}
	for _, id := range []string{"../x", "a/b", "", "a.b"} {
		if err := s.Put("acct", id, Split{Version: SplitVersion}); err != nil {
			t.Fatal(err)
		}
		if _, ok := s.Get("acct", id); ok {
			t.Errorf("id %q is stored", id)
		}
	}
	entries, _ := os.ReadDir(s.Dir)
	if len(entries) != 0 {
		t.Errorf("files written: %v", entries)
	}
	var nilStore *StoryStore
	if _, ok := nilStore.Get("a", "b"); ok || nilStore.Put("a", "b", Split{}) != nil {
		t.Error("a nil store keeps nothing")
	}
}
