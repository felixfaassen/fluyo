package mail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/felixfaassen/fluyo/internal/model"
)

// Alma is the instance's model, which tidies the rule split of a newsletter. Name is the model's
// name, recorded in each split it tidied.
type Alma struct {
	Model model.Client
	Name  string
}

// FeatureTidy names the tidy calls in the audit log.
const FeatureTidy = "updates.tidy"

const maxTidyText = 1500 // characters of a story's text the model reads

const tidyPrompt = `You tidy a newsletter that rules have cut into stories. You get its subject, its sender and each story with its index, title, lead, text, whether it has a picture and its link.
Answer with three lists, empty when nothing needs doing:
- merge: groups of adjacent indices that are one story cut in two, in order, such as [3,4].
- drop: indices of adverts, sponsor blocks and other blocks that are not a story.
- leads: for a story whose lead is empty only, a lead of at most 250 characters in the newsletter's language: one or two plain sentences that say what the story is about, taken from its text. No marketing, no invented facts.
Never change titles, texts, pictures or links.`

var tidySchema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["merge","drop","leads"],"properties":{
"merge":{"type":"array","items":{"type":"array","items":{"type":"integer"}}},
"drop":{"type":"array","items":{"type":"integer"}},
"leads":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["index","lead"],"properties":{"index":{"type":"integer"},"lead":{"type":"string"}}}}}}`)

type tidyOut struct {
	Merge [][]int `json:"merge"`
	Drop  []int   `json:"drop"`
	Leads []struct {
		Index int    `json:"index"`
		Lead  string `json:"lead"`
	} `json:"leads"`
}

// tidyable reports whether Alma has work on sp: a split it has not seen, not whole and not plain,
// with more than one story or a story without a lead.
func tidyable(sp Split) bool {
	if sp.Alma != "" || len(sp.Stories) == 0 || sp.Stories[0].Whole || sp.Stories[0].Plain {
		return false
	}
	if len(sp.Stories) > 1 {
		return true
	}
	return sp.Stories[0].Lead == ""
}

// errInvalid marks output Fluyo cannot apply: the split stays as the rules made it.
var errInvalid = errors.New("tidy: invalid output")

// Tidy asks Alma to tidy sp and applies its answer. A failed call returns the error and sp as it
// was; invalid output returns errInvalid and sp as it was, marked as seen so it is not asked again.
func Tidy(ctx context.Context, a *Alma, subject, sender string, sp Split) (Split, error) {
	var in strings.Builder
	fmt.Fprintf(&in, "Subject: %s\nSender: %s\n", subject, sender)
	for i, s := range sp.Stories {
		fmt.Fprintf(&in, "\n[%d]\nTitle: %s\nLead: %s\nPicture: %t\nLink: %s\nText: %s\n",
			i, s.Title, s.Lead, s.Picture != "", s.Link, clip(strings.Join(strings.Fields(htmlText(s.Text)), " "), maxTidyText))
	}
	res, err := a.Model.Structured(ctx, model.Request{
		Feature: FeatureTidy, System: tidyPrompt,
		Messages: []model.Message{{Role: "user", Content: in.String()}}, Schema: tidySchema, MaxTokens: 2000,
	})
	if err != nil {
		return sp, err
	}
	var out tidyOut
	tidied, ok := Split{}, json.Unmarshal(res.JSON, &out) == nil
	if ok {
		tidied, ok = applyTidy(sp, out)
	}
	if !ok {
		sp.Alma = a.Name
		return sp, errInvalid
	}
	tidied.Alma = a.Name
	return tidied, nil
}

// applyTidy applies the model's answer to sp, or reports it invalid: an unknown index, a merge of
// stories that are not adjacent or that overlaps another, a dropped story that is merged, or no
// story left. Titles, pictures, links and texts stay the sender's own.
func applyTidy(sp Split, out tidyOut) (Split, bool) {
	n := len(sp.Stories)
	known := func(i int) bool { return i >= 0 && i < n }
	group := make([]int, n) // the first index of the merge a story is in, -1 for none
	for i := range group {
		group[i] = -1
	}
	for _, m := range out.Merge {
		if len(m) < 2 {
			return sp, false
		}
		for k, i := range m {
			if !known(i) || group[i] != -1 || k > 0 && i != m[k-1]+1 {
				return sp, false
			}
			group[i] = m[0]
		}
	}
	drop := map[int]bool{}
	for _, i := range out.Drop {
		if !known(i) || group[i] != -1 {
			return sp, false
		}
		drop[i] = true
	}
	stories := append([]SplitStory(nil), sp.Stories...)
	for _, l := range out.Leads {
		lead := strings.Join(strings.Fields(l.Lead), " ")
		if !known(l.Index) {
			return sp, false
		}
		if lead != "" && stories[l.Index].Lead == "" {
			stories[l.Index].Lead, stories[l.Index].LeadByAlma = clip(lead, maxLead), true
		}
	}
	var kept []SplitStory
	for i, s := range stories {
		switch {
		case drop[i]:
		case group[i] != -1 && group[i] != i: // a later part of a merge joins the first
			kept[len(kept)-1].Text += s.Text
		default:
			kept = append(kept, s)
		}
	}
	if len(kept) == 0 {
		return sp, false
	}
	sp.Stories = kept
	return sp, true
}

// tidy runs Tidy on the stored split of e and logs what went wrong. Invalid output is no error:
// the split comes back marked as seen. A failed call is.
func tidy(ctx context.Context, a *Alma, e storyEmail, sp Split) (Split, error) {
	sender := ""
	if len(e.From) > 0 {
		sender = e.From[0].Email
	}
	out, err := Tidy(ctx, a, e.Subject, sender, sp)
	switch {
	case errors.Is(err, errInvalid):
		slog.Warn("alma: the tidy of a split was invalid; the rule split stays", "message", e.ID, "model", a.Name)
		err = nil
	case err != nil:
		slog.Warn("alma: tidying a split failed; it is tried again later", "message", e.ID, "err", err)
	}
	return out, err
}
