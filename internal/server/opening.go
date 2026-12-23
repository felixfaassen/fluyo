package server

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/felixfaassen/fluyo/internal/audit"
)

// Opening documents (#153, Drive canvas row 8): where a Word, Excel or PowerPoint file opens when
// a person clicks it, in the editor in the browser or in the desktop program over WebDAV. An admin
// sets the default for everyone per kind of file and whether people may choose for themselves; each
// person picks per kind within that. The web app reads it; the ⋯ menu on a file always offers both.

// openKinds are the kinds of Office file, in the order the pages show them.
var openKinds = []string{"word", "excel", "powerpoint"}

// openDefault is where a kind opens before an admin set a default: the person is asked.
const openDefault = "ask"

// OpenKind is where one kind of Office file opens for the person, and where that comes from.
type OpenKind struct {
	How     string     `json:"how" enum:"ask,browser,desktop" doc:"Where the file opens: ask (each time), browser (the editor in the browser) or desktop (Word, Excel or PowerPoint over WebDAV)"`
	Default string     `json:"default" enum:"ask,browser,desktop" doc:"The organisation's default for this kind"`
	Own     bool       `json:"own" doc:"true when how is the person's own choice; false when it is the default"`
	At      *time.Time `json:"at,omitempty" doc:"When how was chosen: the person's choice, or the admin's default; absent for the built-in default"`
}

// Opening is where each kind of Office file opens for one person.
type Opening struct {
	Word       OpenKind `json:"word" doc:"Word documents: .docx, .doc, .odt, .rtf"`
	Excel      OpenKind `json:"excel" doc:"Excel sheets: .xlsx, .xls, .ods"`
	PowerPoint OpenKind `json:"powerpoint" doc:"PowerPoint presentations: .pptx, .ppt, .odp"`
	Choose     bool     `json:"choose" doc:"Whether the person may choose for themselves; false: everyone opens files the way the default says"`
	Editor     bool     `json:"editor" doc:"Whether this instance has the editor in the browser; without it a file set to browser opens in the desktop program"`
	SetBy      string   `json:"setBy,omitempty" doc:"The admin who last set the default"`
}

// OrgOpening is the organisation's default for opening Office files, as an admin sets it.
type OrgOpening struct {
	Word       string `json:"word" enum:"ask,browser,desktop" doc:"Where Word documents open for everyone"`
	Excel      string `json:"excel" enum:"ask,browser,desktop" doc:"Where Excel sheets open for everyone"`
	PowerPoint string `json:"powerpoint" enum:"ask,browser,desktop" doc:"Where PowerPoint presentations open for everyone"`
	Choose     bool   `json:"choose" doc:"Whether people may choose for themselves under Settings"`
	Chosen     int    `json:"chosen" readOnly:"true" doc:"How many people chose their own for at least one kind; ignored when set"`
	Editor     bool   `json:"editor" readOnly:"true" doc:"Whether this instance has the editor in the browser; ignored when set"`
	SetBy      string `json:"setBy,omitempty" readOnly:"true" doc:"The admin who last set it; ignored when set"`
}

func (o *OrgOpening) kinds() []*string { return []*string{&o.Word, &o.Excel, &o.PowerPoint} }

func (o *Opening) kinds() []*OpenKind { return []*OpenKind{&o.Word, &o.Excel, &o.PowerPoint} }

// orgOpening is the organisation's default as it stands.
func (c Config) orgOpening() OrgOpening {
	org := c.setting(audit.Org)
	o := OrgOpening{Choose: !org.OpenFixed, Editor: c.Editor != nil}
	for i, k := range o.kinds() {
		*k = openDefault
		if v, ok := org.Open[openKinds[i]]; ok {
			*k = v.How
			o.SetBy = v.By
		}
	}
	if c.Settings != nil {
		o.Chosen = c.Settings.OpenChosen()
	}
	return o
}

// opening is where each kind opens for person.
func (c Config) opening(person string) Opening {
	org := c.setting(audit.Org)
	own := c.setting(person).Open
	o := Opening{Choose: !org.OpenFixed, Editor: c.Editor != nil}
	for i, k := range o.kinds() {
		name := openKinds[i]
		k.How, k.Default = openDefault, openDefault
		if v, ok := org.Open[name]; ok {
			at := v.At
			k.How, k.Default, k.At = v.How, v.How, &at
			o.SetBy = v.By
		}
		if v, ok := own[name]; ok && o.Choose {
			at := v.At
			k.How, k.Own, k.At = v.How, true, &at
		}
	}
	return o
}

func registerOpening(api huma.API, c Config) {
	me := func(ctx context.Context) string { return ctx.Value(identityKey{}).(Identity).User }

	huma.Register(api, huma.Operation{
		OperationID: "get-settings-opening", Method: http.MethodGet, Path: "/api/v1/settings/opening",
		Summary: "Where your Word, Excel and PowerPoint files open", Tags: []string{"Settings"},
		Description: "For each kind of Office file: whether it opens in the editor in the browser, in the desktop program, or asks " +
			"each time, and whether that is your own choice or the organisation's default. Until an admin sets a default, each kind " +
			"asks. With choose false the admin decided for everyone and your own choices do not apply.",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body Opening }, error) {
		return &struct{ Body Opening }{c.opening(me(ctx))}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "put-settings-opening", Method: http.MethodPut, Path: "/api/v1/settings/opening",
		Summary: "Choose where one kind of Office file opens for you", Tags: []string{"Settings"},
		Description: "Sets your own choice for one kind of file; how empty goes back to the organisation's default. When the admin " +
			"does not let people choose for themselves the answer is 409.",
	}, func(ctx context.Context, in *struct {
		Body struct {
			Kind string `json:"kind" enum:"word,excel,powerpoint" doc:"The kind of file"`
			How  string `json:"how" enum:"ask,browser,desktop," doc:"Where it opens; empty for the organisation's default"`
		}
	}) (*struct{ Body Opening }, error) {
		if c.setting(audit.Org).OpenFixed {
			return nil, huma.Error409Conflict("your organisation opens these files the same way for everyone; an admin can let people choose")
		}
		err := c.update(me(ctx), func(s *audit.Setting) {
			if in.Body.How == "" {
				delete(s.Open, in.Body.Kind)
				return
			}
			if s.Open == nil {
				s.Open = map[string]audit.OpenChoice{}
			}
			s.Open[in.Body.Kind] = audit.OpenChoice{How: in.Body.How, At: time.Now().UTC()}
		})
		if err != nil {
			return nil, err
		}
		return &struct{ Body Opening }{c.opening(me(ctx))}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-admin-documents", Method: http.MethodGet, Path: adminPrefix + "/documents",
		Summary: "Where Office files open for everyone (admins only)", Tags: []string{"Admin"},
		Description: "The default for each kind of Office file (ask, browser or desktop), whether people may choose for themselves, " +
			"how many did, and whether this instance has the editor in the browser. Only the accounts fluyo serve names in --admins " +
			"may read it; anyone else gets 403.",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body OrgOpening }, error) {
		if !c.isAdmin(me(ctx)) {
			return nil, errNotAdmin()
		}
		return &struct{ Body OrgOpening }{c.orgOpening()}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "set-admin-documents", Method: http.MethodPut, Path: adminPrefix + "/documents",
		Summary: "Set where Office files open for everyone (admins only)", Tags: []string{"Admin"},
		Description: "Replaces the default for each kind and whether people may choose for themselves. With choose false everyone " +
			"opens files the way the default says; the choices people made are kept and apply again once choose is back on. Only " +
			"the accounts fluyo serve names in --admins may set it; anyone else gets 403.",
	}, func(ctx context.Context, in *struct{ Body OrgOpening }) (*struct{ Body OrgOpening }, error) {
		if !c.isAdmin(me(ctx)) {
			return nil, errNotAdmin()
		}
		now := time.Now().UTC()
		err := c.update(audit.Org, func(s *audit.Setting) {
			if s.Open == nil {
				s.Open = map[string]audit.OpenChoice{}
			}
			for i, k := range in.Body.kinds() {
				if old, ok := s.Open[openKinds[i]]; !ok || old.How != *k {
					s.Open[openKinds[i]] = audit.OpenChoice{How: *k, At: now, By: me(ctx)}
				} else {
					old.By = me(ctx)
					s.Open[openKinds[i]] = old
				}
			}
			s.OpenFixed = !in.Body.Choose
		})
		if err != nil {
			return nil, err
		}
		return &struct{ Body OrgOpening }{c.orgOpening()}, nil
	})
}
