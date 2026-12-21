package calendar

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// Contact is one card in the user's address books.
type Contact struct {
	ID           string   `json:"id" doc:"Contact id"`
	Name         string   `json:"name" doc:"Full name"`
	Emails       []string `json:"emails" doc:"Mail addresses"`
	Phones       []string `json:"phones" doc:"Phone numbers"`
	Organization string   `json:"organization,omitempty" doc:"Organization"`
}

// NewContact is a contact to add to the default address book.
type NewContact struct {
	Name         string   `json:"name" minLength:"1" maxLength:"255" doc:"Full name"`
	Emails       []string `json:"emails,omitempty" maxItems:"20" doc:"Mail addresses"`
	Phones       []string `json:"phones,omitempty" maxItems:"20" doc:"Phone numbers"`
	Organization string   `json:"organization,omitempty" maxLength:"255" doc:"Organization"`
}

// ContactChange changes a contact; absent fields stay as they are. A list given replaces the old one.
type ContactChange struct {
	Name         *string  `json:"name,omitempty" minLength:"1" maxLength:"255" doc:"New full name"`
	Emails       []string `json:"emails,omitempty" maxItems:"20" doc:"The mail addresses, replacing the old ones"`
	Phones       []string `json:"phones,omitempty" maxItems:"20" doc:"The phone numbers, replacing the old ones"`
	Organization *string  `json:"organization,omitempty" maxLength:"255" doc:"New organization; empty removes it"`
}

type jsCard struct {
	ID   string `json:"id"`
	Name struct {
		Full       string `json:"full"`
		Components []struct {
			Kind  string `json:"kind"`
			Value string `json:"value"`
		} `json:"components"`
	} `json:"name"`
	Emails        map[string]struct{ Address string } `json:"emails"`
	Phones        map[string]struct{ Number string }  `json:"phones"`
	Organizations map[string]struct{ Name string }    `json:"organizations"`
}

var cardProps = []string{"id", "name", "emails", "phones", "organizations"}

func (j jsCard) contact() Contact {
	c := Contact{ID: j.ID, Name: j.Name.Full, Emails: []string{}, Phones: []string{}}
	if c.Name == "" {
		var parts []string
		for _, p := range j.Name.Components {
			if p.Kind != "separator" && p.Value != "" {
				parts = append(parts, p.Value)
			}
		}
		c.Name = strings.Join(parts, " ")
	}
	for _, k := range slices.Sorted(maps.Keys(j.Emails)) {
		c.Emails = append(c.Emails, j.Emails[k].Address)
	}
	for _, k := range slices.Sorted(maps.Keys(j.Phones)) {
		c.Phones = append(c.Phones, j.Phones[k].Number)
	}
	for _, k := range slices.Sorted(maps.Keys(j.Organizations)) {
		if c.Organization == "" {
			c.Organization = j.Organizations[k].Name
		}
	}
	return c
}

func emailsJS(l []string) (map[string]any, error) {
	out := map[string]any{}
	for i, a := range l {
		if err := validAddress(jmap.Address{Email: a}); err != nil {
			return nil, err
		}
		out[fmt.Sprintf("e%d", i+1)] = map[string]any{"@type": "EmailAddress", "address": a}
	}
	return out, nil
}

func phonesJS(l []string) map[string]any {
	out := map[string]any{}
	for i, p := range l {
		out[fmt.Sprintf("p%d", i+1)] = map[string]any{"@type": "Phone", "number": p}
	}
	return out
}

func orgJS(name string) any {
	if name == "" {
		return nil
	}
	return map[string]any{"o1": map[string]any{"@type": "Organization", "name": name}}
}

// Contacts lists the contacts of the user's own address books, by name; with text, only those
// whose name, address, phone or organization holds it.
// shortcut: the first 200 cards only; page once address books grow past that.
func (c *Calendar) Contacts(ctx context.Context, text string) ([]Contact, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	q := map[string]any{"accountId": c.c.AccountID(), "limit": 200}
	if text != "" {
		q["filter"] = map[string]any{"text": text}
	}
	res, err := c.call(ctx, jmap.Invocation{"ContactCard/query", q, "0"},
		jmap.Invocation{"ContactCard/get", map[string]any{"accountId": c.c.AccountID(), "properties": cardProps,
			"#ids": map[string]any{"resultOf": "0", "name": "ContactCard/query", "path": "/ids"}}, "1"})
	if err != nil {
		return nil, err
	}
	var g struct {
		List []jsCard `json:"list"`
	}
	_ = json.Unmarshal(res[1], &g)
	out := []Contact{}
	for _, j := range g.List {
		out = append(out, j.contact())
	}
	slices.SortFunc(out, func(x, y Contact) int { return cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)) })
	return out, nil
}

// Contact reads one contact.
func (c *Calendar) Contact(ctx context.Context, id string) (Contact, error) {
	if err := c.ready(ctx); err != nil {
		return Contact{}, err
	}
	res, err := c.call(ctx, jmap.Invocation{"ContactCard/get", map[string]any{"accountId": c.c.AccountID(), "ids": []string{id}, "properties": cardProps}, "0"})
	if err != nil {
		return Contact{}, err
	}
	var g struct {
		List []jsCard `json:"list"`
	}
	if json.Unmarshal(res[0], &g) != nil || len(g.List) == 0 {
		return Contact{}, ErrNotFound
	}
	return g.List[0].contact(), nil
}

// AddContact adds a contact to the user's default address book.
func (c *Calendar) AddContact(ctx context.Context, n NewContact) (Contact, error) {
	if err := c.ready(ctx); err != nil {
		return Contact{}, err
	}
	res, err := c.call(ctx, jmap.Invocation{"AddressBook/get", map[string]any{"accountId": c.c.AccountID()}, "0"})
	if err != nil {
		return Contact{}, err
	}
	var g struct {
		List []struct {
			ID        string `json:"id"`
			IsDefault bool   `json:"isDefault"`
		} `json:"list"`
	}
	_ = json.Unmarshal(res[0], &g)
	book := ""
	for _, b := range g.List {
		if b.IsDefault || book == "" {
			book = b.ID
		}
	}
	if book == "" {
		return Contact{}, fmt.Errorf("%w: you have no address book", ErrInvalid)
	}
	card := map[string]any{"@type": "Card", "version": "1.0", "kind": "individual", "addressBookIds": map[string]bool{book: true},
		"name": map[string]any{"@type": "Name", "full": n.Name}}
	if len(n.Emails) > 0 {
		if card["emails"], err = emailsJS(n.Emails); err != nil {
			return Contact{}, err
		}
	}
	if len(n.Phones) > 0 {
		card["phones"] = phonesJS(n.Phones)
	}
	if n.Organization != "" {
		card["organizations"] = orgJS(n.Organization)
	}
	id, err := c.set(ctx, "ContactCard/set", "contact", map[string]any{"accountId": c.c.AccountID(), "create": map[string]any{"k": card}})
	if err != nil {
		return Contact{}, err
	}
	return c.Contact(ctx, id)
}

// EditContact changes a contact.
func (c *Calendar) EditContact(ctx context.Context, id string, ch ContactChange) (Contact, error) {
	if _, err := c.Contact(ctx, id); err != nil {
		return Contact{}, err
	}
	patch := map[string]any{}
	if ch.Name != nil {
		patch["name"] = map[string]any{"@type": "Name", "full": *ch.Name}
	}
	if ch.Emails != nil {
		e, err := emailsJS(ch.Emails)
		if err != nil {
			return Contact{}, err
		}
		patch["emails"] = e
	}
	if ch.Phones != nil {
		patch["phones"] = phonesJS(ch.Phones)
	}
	if ch.Organization != nil {
		patch["organizations"] = orgJS(*ch.Organization)
	}
	if len(patch) > 0 {
		if _, err := c.set(ctx, "ContactCard/set", "contact", map[string]any{"accountId": c.c.AccountID(), "update": map[string]any{id: patch}}); err != nil {
			return Contact{}, err
		}
	}
	return c.Contact(ctx, id)
}
