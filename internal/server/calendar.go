package server

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/felixfaassen/fluyo/internal/calendar"
)

// Calendar is what the API needs of one user's calendars and contacts; *calendar.Calendar implements it.
type Calendar interface {
	Calendars(ctx context.Context) ([]calendar.Cal, error)
	Events(ctx context.Context, after, before time.Time, calendarID string) ([]calendar.Event, error)
	Event(ctx context.Context, id string) (calendar.Event, error)
	Create(ctx context.Context, n calendar.NewEvent) (calendar.Event, error)
	Update(ctx context.Context, id string, ch calendar.EventChange) (calendar.Event, error)
	Delete(ctx context.Context, id string) error
	Respond(ctx context.Context, id, status string) (calendar.Event, error)
	Invitations(ctx context.Context, now time.Time) (int, error)
	FreeTime(ctx context.Context, q calendar.FreeQuery) (calendar.Free, error)
	Contacts(ctx context.Context, text string) ([]calendar.Contact, error)
	Contact(ctx context.Context, id string) (calendar.Contact, error)
	AddContact(ctx context.Context, n calendar.NewContact) (calendar.Contact, error)
	EditContact(ctx context.Context, id string, ch calendar.ContactChange) (calendar.Contact, error)
	Busy(ctx context.Context, after, before time.Time) ([]calendar.Period, error)
	Book(ctx context.Context, b calendar.Booking, r calendar.BookRequest, booked []time.Time, now time.Time) (calendar.Event, error)
	BookingKey(ctx context.Context) (string, error)
	ShareDefault(ctx context.Context, details bool) error
	Rooms(ctx context.Context) ([]calendar.Room, error)
	SharedCalendars(ctx context.Context) ([]calendar.SharedCal, error)
	CreateShared(ctx context.Context, name string) (calendar.SharedCal, error)
	SetShared(ctx context.Context, id string, on bool) (calendar.SharedCal, error)
}

// CalendarOpener returns the calendars and contacts of the user who owns the access token.
type CalendarOpener func(token string) Calendar

// EventID is the event id path parameter.
type EventID struct {
	ID string `path:"id" maxLength:"512" doc:"Event id, as list-events gives it"`
}

// ContactID is the contact id path parameter.
type ContactID struct {
	ID string `path:"id" maxLength:"255" doc:"Contact id, as list-contacts gives it"`
}

type eventOutput struct{ Body calendar.Event }

type contactOutput struct{ Body calendar.Contact }

const (
	calPrefix     = "/api/v1/calendar"
	contactPrefix = "/api/v1/contacts"
)

func registerCalendar(api huma.API, c Config) {
	open := func(ctx context.Context) (Calendar, error) {
		if c.Calendar == nil {
			return nil, huma.Error501NotImplemented("calendars are not served here")
		}
		return c.Calendar(ctx.Value(tokenKey{}).(string)), nil
	}
	event := func(ctx context.Context, e calendar.Event, err error) (*eventOutput, error) {
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		return &eventOutput{e}, nil
	}
	contact := func(ctx context.Context, k calendar.Contact, err error) (*contactOutput, error) {
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		return &contactOutput{k}, nil
	}

	huma.Register(api, huma.Operation{
		OperationID: "list-calendars", Method: http.MethodGet, Path: calPrefix + "/calendars",
		Summary: "List calendars: your own and those shared with you", Tags: []string{"Calendar"},
		Description: "Your own calendars, a colleague's they shared with you, and the organisation's calendars everyone reads (org). " +
			"The accounts of the organisation's groups are left out: their own calendars are no one's.",
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			Items []calendar.Cal `json:"items" doc:"Your own first"`
		}
	}, error) {
		x, err := open(ctx)
		if err != nil {
			return nil, err
		}
		c.orgShare(ctx, false)
		items, err := x.Calendars(ctx)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		out := &struct {
			Body struct {
				Items []calendar.Cal `json:"items" doc:"Your own first"`
			}
		}{}
		out.Body.Items = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-events", Method: http.MethodGet, Path: calPrefix + "/events",
		Summary: "List events in a period", Tags: []string{"Calendar"},
		Description: "Every event between after and before in your own calendars and those shared with you, by start; " +
			"recurring events as their occurrences. A colleague's private event comes back as busy time only: start, end " +
			"and privacy, without title, location, description or attendees.",
	}, func(ctx context.Context, in *struct {
		After    time.Time `query:"after" required:"true" doc:"Start of the period (RFC 3339)"`
		Before   time.Time `query:"before" required:"true" doc:"End of the period (RFC 3339), at most a year after after"`
		Calendar string    `query:"calendar" maxLength:"255" doc:"Only this calendar, by its id from list-calendars"`
	}) (*struct {
		Body struct {
			Items []calendar.Event `json:"items" doc:"By start"`
		}
	}, error) {
		x, err := open(ctx)
		if err != nil {
			return nil, err
		}
		items, err := x.Events(ctx, in.After, in.Before, in.Calendar)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		out := &struct {
			Body struct {
				Items []calendar.Event `json:"items" doc:"By start"`
			}
		}{}
		out.Body.Items = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "read-event", Method: http.MethodGet, Path: calPrefix + "/events/{id}",
		Summary: "Read an event", Tags: []string{"Calendar"},
	}, func(ctx context.Context, in *EventID) (*eventOutput, error) {
		x, err := open(ctx)
		if err != nil {
			return nil, err
		}
		e, err := x.Event(ctx, in.ID)
		return event(ctx, e, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "create-event", Method: http.MethodPost, Path: calPrefix + "/events", DefaultStatus: http.StatusCreated,
		Summary: "Create an event and invite its attendees", Tags: []string{"Calendar"},
		Description: "You organize the event; every attendee gets an invitation by mail, with links to answer it, and an invitee " +
			"on this instance finds it in their calendar at once. private makes it busy time only for colleagues.",
	}, func(ctx context.Context, in *struct{ Body calendar.NewEvent }) (*eventOutput, error) {
		x, err := open(ctx)
		if err != nil {
			return nil, err
		}
		e, err := x.Create(ctx, in.Body)
		if err == nil {
			target(ctx, e.ID)
		}
		return event(ctx, e, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-event", Method: http.MethodPatch, Path: calPrefix + "/events/{id}",
		Summary: "Change or move an event", Tags: []string{"Calendar"},
		Description: "Fields left out stay as they are; a new start without an end moves the event and keeps its length. " +
			"The attendees get the update by mail. When the time changes, every attendee but the organizer is asked again " +
			"(needs-action). An added attendee gets an invitation, a removed one a cancellation.",
	}, func(ctx context.Context, in *struct {
		EventID
		Body calendar.EventChange
	}) (*eventOutput, error) {
		x, err := open(ctx)
		if err != nil {
			return nil, err
		}
		e, err := x.Update(ctx, in.ID, in.Body)
		return event(ctx, e, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-event", Method: http.MethodDelete, Path: calPrefix + "/events/{id}", DefaultStatus: http.StatusNoContent,
		Summary: "Delete an event", Tags: []string{"Calendar"},
		Description: "For an event you organize, every attendee gets a cancellation by mail.",
	}, func(ctx context.Context, in *EventID) (*struct{}, error) {
		x, err := open(ctx)
		if err != nil {
			return nil, err
		}
		return nil, apiErr(ctx, x.Delete(ctx, in.ID))
	})

	huma.Register(api, huma.Operation{
		OperationID: "respond-event", Method: http.MethodPost, Path: calPrefix + "/events/{id}/respond",
		Summary: "Answer an invitation", Tags: []string{"Calendar"},
		Description: "Takes the invitation in your own calendar; the organizer gets the answer.",
	}, func(ctx context.Context, in *struct {
		EventID
		Body struct {
			Status string `json:"status" enum:"accepted,declined,tentative" doc:"Your answer"`
		}
	}) (*eventOutput, error) {
		target(ctx, in.Body.Status)
		x, err := open(ctx)
		if err != nil {
			return nil, err
		}
		e, err := x.Respond(ctx, in.ID, in.Body.Status)
		return event(ctx, e, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "count-invitations", Method: http.MethodGet, Path: calPrefix + "/invitations/count",
		Summary: "Count the invitations you have not answered", Tags: []string{"Calendar"},
		Description: "The events in your own calendar that have not ended and are not cancelled, organized by someone else, where you have not " +
			"answered yet (needs-action): like unread mail, the number drops when you answer with respond-event. A recurring " +
			"event counts once while an occurrence is still to come. Fluyo looks at the first " + strconv.Itoa(calendar.InvitationWindow) +
			" coming events you organize or are invited to, by start; an invitation past those is not counted.",
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			Count int `json:"count" doc:"Invitations without an answer"`
		}
	}, error) {
		x, err := open(ctx)
		if err != nil {
			return nil, err
		}
		n, err := x.Invitations(ctx, time.Now())
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		out := &struct {
			Body struct {
				Count int `json:"count" doc:"Invitations without an answer"`
			}
		}{}
		out.Body.Count = n
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "find-free-time", Method: http.MethodPost, Path: calPrefix + "/free-time",
		Summary: "Find when several people are free", Tags: []string{"Calendar"},
		Description: "Reads the busy time of you and the given colleagues on this instance in one request, and returns the periods " +
			"within the working day (09:00 to 17:00, Monday to Friday, Europe/Amsterdam by default) when everyone is free for at " +
			"least minutes. Every colleague's busy time is readable; a title comes only from a calendar shared with you. Changes nothing.",
	}, func(ctx context.Context, in *struct{ Body calendar.FreeQuery }) (*struct{ Body calendar.Free }, error) {
		target(ctx, in.Body.People...)
		x, err := open(ctx)
		if err != nil {
			return nil, err
		}
		f, err := x.FreeTime(ctx, in.Body)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		return &struct{ Body calendar.Free }{f}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-contacts", Method: http.MethodGet, Path: contactPrefix,
		Summary: "List or search contacts", Tags: []string{"Contacts"},
		Description: "The contacts in your own address books, by name; with q, those whose name, address, phone or organization holds it. " +
			"A contact added a moment ago may take a second to show up in a search.",
	}, func(ctx context.Context, in *struct {
		Q string `query:"q" maxLength:"255" doc:"Words to find"`
	}) (*struct {
		Body struct {
			Items []calendar.Contact `json:"items" doc:"By name"`
		}
	}, error) {
		x, err := open(ctx)
		if err != nil {
			return nil, err
		}
		items, err := x.Contacts(ctx, in.Q)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		out := &struct {
			Body struct {
				Items []calendar.Contact `json:"items" doc:"By name"`
			}
		}{}
		out.Body.Items = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "read-contact", Method: http.MethodGet, Path: contactPrefix + "/{id}",
		Summary: "Read a contact", Tags: []string{"Contacts"},
	}, func(ctx context.Context, in *ContactID) (*contactOutput, error) {
		x, err := open(ctx)
		if err != nil {
			return nil, err
		}
		k, err := x.Contact(ctx, in.ID)
		return contact(ctx, k, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "create-contact", Method: http.MethodPost, Path: contactPrefix, DefaultStatus: http.StatusCreated,
		Summary: "Add a contact", Tags: []string{"Contacts"},
		Description: "Adds it to your default address book, which phone and desktop apps see over CardDAV.",
	}, func(ctx context.Context, in *struct{ Body calendar.NewContact }) (*contactOutput, error) {
		x, err := open(ctx)
		if err != nil {
			return nil, err
		}
		k, err := x.AddContact(ctx, in.Body)
		if err == nil {
			target(ctx, k.ID)
		}
		return contact(ctx, k, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-contact", Method: http.MethodPatch, Path: contactPrefix + "/{id}",
		Summary: "Change a contact", Tags: []string{"Contacts"},
		Description: "Fields left out stay as they are; a list given replaces the old one.",
	}, func(ctx context.Context, in *struct {
		ContactID
		Body calendar.ContactChange
	}) (*contactOutput, error) {
		x, err := open(ctx)
		if err != nil {
			return nil, err
		}
		k, err := x.EditContact(ctx, in.ID, in.Body)
		return contact(ctx, k, err)
	})
}
