package mail

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/model"
)

// fakeModel answers every call with out, or fails with err, and keeps the requests.
type fakeModel struct {
	out  string
	err  error
	reqs []model.Request
}

func (f *fakeModel) Structured(_ context.Context, r model.Request) (model.Result, error) {
	f.reqs = append(f.reqs, r)
	if f.err != nil {
		return model.Result{}, f.err
	}
	return model.Result{JSON: json.RawMessage(f.out), InputTokens: 10, OutputTokens: 2}, nil
}

func fourStories() Split {
	return Split{Version: SplitVersion, Stories: []SplitStory{
		{Title: "Market", Lead: "Soup is free", Text: "<p>Soup is free</p>", Picture: "cid:p1", Link: "https://a.example/1"},
		{Title: "Market, part two", Text: "<p>Bring a bowl</p>", Picture: "cid:p2", Link: "https://a.example/2"},
		{Title: "Sponsored", Lead: "Buy shoes", Text: "<p>Buy shoes</p>"},
		{Title: "Concert", Text: "<p>Jazz <strong>tonight</strong> in the hall.</p>", Picture: "https://a.example/c.jpg"},
	}}
}

func TestTidyAppliesMergeDropAndLeads(t *testing.T) {
	f := &fakeModel{out: `{"merge":[[0,1]],"drop":[2],"leads":[{"index":3,"lead":"  Jazz in the hall\ntonight. "},{"index":0,"lead":"not used: it has a lead"}]}`}
	sp, err := Tidy(context.Background(), &Alma{Model: f, Name: "m1"}, "Weekly", "news@a.example", fourStories())
	if err != nil {
		t.Fatal(err)
	}
	if sp.Alma != "m1" || len(sp.Stories) != 2 {
		t.Fatalf("%+v", sp)
	}
	a, b := sp.Stories[0], sp.Stories[1]
	if a.Title != "Market" || a.Lead != "Soup is free" || a.LeadByAlma || a.Picture != "cid:p1" || a.Link != "https://a.example/1" ||
		a.Text != "<p>Soup is free</p><p>Bring a bowl</p>" {
		t.Errorf("merge keeps the first title, picture and link and joins the texts: %+v", a)
	}
	if b.Title != "Concert" || b.Lead != "Jazz in the hall tonight." || !b.LeadByAlma || b.Text != "<p>Jazz <strong>tonight</strong> in the hall.</p>" || b.Picture != "https://a.example/c.jpg" {
		t.Errorf("a lead for the story without one, its own text untouched: %+v", b)
	}
	in := f.reqs[0].Messages[0].Content
	if f.reqs[0].Feature != FeatureTidy || !strings.Contains(in, "[3]\nTitle: Concert\nLead: \nPicture: true") || !strings.Contains(in, "Text: Jazz tonight in the hall.") {
		t.Errorf("the model reads each story as plain text: %q", in)
	}
}

func TestTidyKeepsTheRuleSplit(t *testing.T) {
	rules := fourStories()
	for name, out := range map[string]string{
		"unknown index":     `{"merge":[],"drop":[7],"leads":[]}`,
		"not adjacent":      `{"merge":[[0,2]],"drop":[],"leads":[]}`,
		"overlapping":       `{"merge":[[0,1],[1,2]],"drop":[],"leads":[]}`,
		"drop a merged one": `{"merge":[[0,1]],"drop":[1],"leads":[]}`,
		"drop all":          `{"merge":[],"drop":[0,1,2,3],"leads":[]}`,
		"lead out of range": `{"merge":[],"drop":[],"leads":[{"index":9,"lead":"x"}]}`,
		"not the schema":    `[1,2]`,
	} {
		sp, err := Tidy(context.Background(), &Alma{Model: &fakeModel{out: out}, Name: "m1"}, "s", "f", rules)
		if !errors.Is(err, errInvalid) || sp.Alma != "m1" || len(sp.Stories) != 4 || sp.Stories[3].Lead != "" {
			t.Errorf("%s: %v %+v", name, err, sp)
		}
	}
	sp, err := Tidy(context.Background(), &Alma{Model: &fakeModel{err: errors.New("model openai: HTTP 500")}, Name: "m1"}, "s", "f", rules)
	if err == nil || sp.Alma != "" || len(sp.Stories) != 4 {
		t.Errorf("a failed call keeps the split unseen, to try again: %v %+v", err, sp)
	}
}

func TestTidyable(t *testing.T) {
	for _, c := range []struct {
		sp   Split
		want bool
	}{
		{fourStories(), true},
		{Split{Stories: []SplitStory{{Title: "a"}}}, true},
		{Split{Stories: []SplitStory{{Title: "a", Lead: "b"}}}, false},
		{Split{Stories: []SplitStory{{Title: "a", Whole: true}}}, false},
		{Split{Stories: []SplitStory{{Title: "a", Plain: true}}}, false},
		{Split{Alma: "m1", Stories: fourStories().Stories}, false},
	} {
		if got := tidyable(c.sp); got != c.want {
			t.Errorf("tidyable(%+v) = %v", c.sp, got)
		}
	}
}

// TestAlmaTidiesOnArrivalAndTheBackCatalogue: SplitNew tidies new splits, TidyBack older ones,
// each split once, and a re-split by new rules is tidied again.
func TestAlmaTidiesOnArrivalAndTheBackCatalogue(t *testing.T) {
	ctx := context.Background()
	f := updates()
	u4 := *f.emails["u3"]
	u4.ID, u4.ReceivedAt = "u4", u4.ReceivedAt.Add(time.Hour)
	u4.BodyValues = map[string]struct {
		Value string `json:"value"`
	}{"1": {"<h2>Market</h2><p>Soup is free today at the market.</p><h2>Sponsored</h2><p>Buy shoes</p>"}}
	f.emails["u4"] = &u4
	store := &StoryStore{Dir: t.TempDir()}
	m := f.serve(t).WithStories(store)
	if err := store.Put(m.acct, "u1", fourStories()); err != nil { // an older split Alma has not seen
		t.Fatal(err)
	}
	fm := &fakeModel{out: `{"merge":[],"drop":[1],"leads":[]}`}
	a := &Alma{Model: fm, Name: "m1"}
	if n, err := m.SplitNew(ctx, time.Date(2026, 12, 4, 7, 30, 0, 0, time.UTC), a); err != nil || n != 3 {
		t.Fatalf("SplitNew: %d %v", n, err)
	}
	if sp, _ := store.Get(m.acct, "u4"); sp.Alma != "m1" || len(sp.Stories) != 1 || sp.Stories[0].Title != "Market" {
		t.Errorf("the new newsletter is tidied on arrival: %+v", sp)
	}
	if len(fm.reqs) != 1 {
		t.Errorf("whole and plain splits are left alone: %d calls", len(fm.reqs))
	}
	if n, err := m.TidyBack(ctx, a); err != nil || n != 1 {
		t.Fatalf("TidyBack: %d %v", n, err)
	}
	if sp, _ := store.Get(m.acct, "u1"); sp.Alma != "m1" || len(sp.Stories) != 3 {
		t.Errorf("the back catalogue is tidied: %+v", sp)
	}
	if n, _ := m.TidyBack(ctx, a); n != 0 || len(fm.reqs) != 2 {
		t.Errorf("a split is tidied once: %d, %d calls", n, len(fm.reqs))
	}
	// New rules split u4 again; the new split is Alma's to tidy again.
	old, _ := store.Get(m.acct, "u4")
	old.Version = SplitVersion - 1
	if err := store.Put(m.acct, "u4", old); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Stories(ctx, "u4", ""); err != nil {
		t.Fatal(err)
	}
	if sp, _ := store.Get(m.acct, "u4"); sp.Alma != "" || len(sp.Stories) != 2 {
		t.Errorf("a re-split clears Alma's mark: %+v", sp)
	}
	if n, _ := m.TidyBack(ctx, a); n != 1 {
		t.Errorf("and it is tidied again: %d", n)
	}
	// Without Alma nothing is asked.
	if n, err := m.TidyBack(ctx, nil); n != 0 || err != nil {
		t.Errorf("no model: %d %v", n, err)
	}
}

// TestTidyBackStopsAtAFailedCall: a model that is down is asked once per tick, not per split.
func TestTidyBackStopsAtAFailedCall(t *testing.T) {
	ctx := context.Background()
	f := updates()
	store := &StoryStore{Dir: t.TempDir()}
	m := f.serve(t).WithStories(store)
	for _, id := range []string{"u1", "u2", "u3"} {
		if err := store.Put(m.acct, id, fourStories()); err != nil {
			t.Fatal(err)
		}
	}
	fm := &fakeModel{err: errors.New("model anthropic: HTTP 529")}
	if n, err := m.TidyBack(ctx, &Alma{Model: fm, Name: "m1"}); n != 0 || err != nil || len(fm.reqs) != 1 {
		t.Errorf("%d %v, %d calls", n, err, len(fm.reqs))
	}
	if sp, _ := store.Get(m.acct, "u3"); sp.Alma != "" {
		t.Error("a failed call leaves the split for a later tick")
	}
}
