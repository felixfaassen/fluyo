package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/felixfaassen/fluyo/internal/calendar"
)

// Calendars lists the user's own calendars and those shared with them.
func (c *Client) Calendars(ctx context.Context) ([]calendar.Cal, []byte, error) {
	var out struct{ Items []calendar.Cal }
	raw, err := c.do(ctx, "list-calendars", "", http.MethodGet, "/calendar/calendars", nil, &out)
	return out.Items, raw, err
}

// Events lists the events between after and before, in calendarID or in every calendar.
func (c *Client) Events(ctx context.Context, after, before time.Time, calendarID string) ([]calendar.Event, []byte, error) {
	q := url.Values{"after": {after.Format(time.RFC3339)}, "before": {before.Format(time.RFC3339)}}
	if calendarID != "" {
		q.Set("calendar", calendarID)
	}
	var out struct{ Items []calendar.Event }
	raw, err := c.do(ctx, "list-events", "", http.MethodGet, "/calendar/events?"+q.Encode(), nil, &out)
	return out.Items, raw, err
}

// Event reads one event.
func (c *Client) Event(ctx context.Context, id string) (calendar.Event, []byte, error) {
	var out calendar.Event
	raw, err := c.do(ctx, "read-event", id, http.MethodGet, "/calendar/events/"+url.PathEscape(id), nil, &out)
	return out, raw, err
}

// CreateEvent creates an event and invites its attendees.
func (c *Client) CreateEvent(ctx context.Context, n calendar.NewEvent) (calendar.Event, []byte, error) {
	var out calendar.Event
	raw, err := c.do(ctx, "create-event", "", http.MethodPost, "/calendar/events", n, &out)
	return out, raw, err
}

// UpdateEvent changes or moves an event.
func (c *Client) UpdateEvent(ctx context.Context, id string, ch calendar.EventChange) (calendar.Event, []byte, error) {
	var out calendar.Event
	raw, err := c.do(ctx, "update-event", id, http.MethodPatch, "/calendar/events/"+url.PathEscape(id), ch, &out)
	return out, raw, err
}

// DeleteEvent deletes an event; attendees get a cancellation.
func (c *Client) DeleteEvent(ctx context.Context, id string) error {
	_, err := c.do(ctx, "delete-event", id, http.MethodDelete, "/calendar/events/"+url.PathEscape(id), nil, nil)
	return err
}

// Respond answers an invitation: accepted, declined or tentative.
func (c *Client) Respond(ctx context.Context, id, status string) (calendar.Event, []byte, error) {
	var out calendar.Event
	raw, err := c.do(ctx, "respond-event", id, http.MethodPost, "/calendar/events/"+url.PathEscape(id)+"/respond",
		map[string]string{"status": status}, &out)
	return out, raw, err
}

// Invitations counts the invitations the user has not answered yet.
func (c *Client) Invitations(ctx context.Context) (int, []byte, error) {
	var out struct{ Count int }
	raw, err := c.do(ctx, "count-invitations", "", http.MethodGet, "/calendar/invitations/count", nil, &out)
	return out.Count, raw, err
}

// FreeTime finds when the user and the people are free together.
func (c *Client) FreeTime(ctx context.Context, q calendar.FreeQuery) (calendar.Free, []byte, error) {
	var out calendar.Free
	raw, err := c.do(ctx, "find-free-time", "", http.MethodPost, "/calendar/free-time", q, &out)
	return out, raw, err
}

// Contacts lists the contacts, or those holding text.
func (c *Client) Contacts(ctx context.Context, text string) ([]calendar.Contact, []byte, error) {
	path := "/contacts"
	if text != "" {
		path += "?" + url.Values{"q": {text}}.Encode()
	}
	var out struct{ Items []calendar.Contact }
	raw, err := c.do(ctx, "list-contacts", "", http.MethodGet, path, nil, &out)
	return out.Items, raw, err
}

// Contact reads one contact.
func (c *Client) Contact(ctx context.Context, id string) (calendar.Contact, []byte, error) {
	var out calendar.Contact
	raw, err := c.do(ctx, "read-contact", id, http.MethodGet, "/contacts/"+url.PathEscape(id), nil, &out)
	return out, raw, err
}

// AddContact adds a contact to the default address book.
func (c *Client) AddContact(ctx context.Context, n calendar.NewContact) (calendar.Contact, []byte, error) {
	var out calendar.Contact
	raw, err := c.do(ctx, "create-contact", "", http.MethodPost, "/contacts", n, &out)
	return out, raw, err
}

// EditContact changes a contact.
func (c *Client) EditContact(ctx context.Context, id string, ch calendar.ContactChange) (calendar.Contact, []byte, error) {
	var out calendar.Contact
	raw, err := c.do(ctx, "update-contact", id, http.MethodPatch, "/contacts/"+url.PathEscape(id), ch, &out)
	return out, raw, err
}

// Booking reads the user's booking page: its settings and link.
func (c *Client) Booking(ctx context.Context) (calendar.BookingPage, []byte, error) {
	var out calendar.BookingPage
	raw, err := c.do(ctx, "get-settings-booking", "", http.MethodGet, "/settings/booking", nil, &out)
	return out, raw, err
}

// SetBooking replaces the booking page's settings.
func (c *Client) SetBooking(ctx context.Context, b calendar.Booking) (calendar.BookingPage, []byte, error) {
	var out calendar.BookingPage
	raw, err := c.do(ctx, "put-settings-booking", "", http.MethodPut, "/settings/booking", b, &out)
	return out, raw, err
}

// BookingPolicy reads the booking policy for everyone; only an admin may.
func (c *Client) BookingPolicy(ctx context.Context) (calendar.Policy, []byte, error) {
	var out calendar.Policy
	raw, err := c.do(ctx, "get-admin-booking", "", http.MethodGet, "/admin/booking", nil, &out)
	return out, raw, err
}

// SetBookingPolicy replaces the booking policy for everyone; only an admin may.
func (c *Client) SetBookingPolicy(ctx context.Context, p calendar.Policy) (calendar.Policy, []byte, error) {
	var out calendar.Policy
	raw, err := c.do(ctx, "set-admin-booking", "", http.MethodPut, "/admin/booking", p, &out)
	return out, raw, err
}

// PageStyle reads the look of the public booking pages for everyone; only an admin may.
func (c *Client) PageStyle(ctx context.Context) (calendar.PageStyle, []byte, error) {
	var out calendar.PageStyle
	raw, err := c.do(ctx, "get-admin-booking-style", "", http.MethodGet, "/admin/booking/style", nil, &out)
	return out, raw, err
}

// SetPageStyle replaces the look of the public booking pages for everyone; only an admin may.
func (c *Client) SetPageStyle(ctx context.Context, p calendar.PageStyle) (calendar.PageStyle, []byte, error) {
	var out calendar.PageStyle
	raw, err := c.do(ctx, "set-admin-booking-style", "", http.MethodPut, "/admin/booking/style", p, &out)
	return out, raw, err
}

// OwnStyle reads the user's own style sheet for their booking page.
func (c *Client) OwnStyle(ctx context.Context) (calendar.OwnStyle, []byte, error) {
	var out calendar.OwnStyle
	raw, err := c.do(ctx, "get-settings-booking-style", "", http.MethodGet, "/settings/booking/style", nil, &out)
	return out, raw, err
}

// SetOwnStyle replaces the user's own style sheet for their booking page; "" removes it.
func (c *Client) SetOwnStyle(ctx context.Context, css string) (calendar.OwnStyle, []byte, error) {
	var out calendar.OwnStyle
	raw, err := c.do(ctx, "put-settings-booking-style", "", http.MethodPut, "/settings/booking/style", map[string]string{"css": css}, &out)
	return out, raw, err
}

// BookingSlots lists the times the booking page offers for minutes (0: its first length), between
// after and before (zero: now and the page's reach).
func (c *Client) BookingSlots(ctx context.Context, minutes int, after, before time.Time) (calendar.Offers, []byte, error) {
	q := url.Values{}
	if minutes > 0 {
		q.Set("minutes", strconv.Itoa(minutes))
	}
	if !after.IsZero() {
		q.Set("after", after.Format(time.RFC3339))
	}
	if !before.IsZero() {
		q.Set("before", before.Format(time.RFC3339))
	}
	var out calendar.Offers
	raw, err := c.do(ctx, "list-booking-slots", "", http.MethodGet, "/calendar/booking/slots?"+q.Encode(), nil, &out)
	return out, raw, err
}

// Book books a time on the user's booking page for someone; they get an invitation.
func (c *Client) Book(ctx context.Context, r calendar.BookRequest) (calendar.Booked, []byte, error) {
	var out calendar.Booked
	raw, err := c.do(ctx, "create-booking", "", http.MethodPost, "/calendar/booking", r, &out)
	return out, raw, err
}

// Bookings lists what was booked through the user's booking page.
func (c *Client) Bookings(ctx context.Context) ([]calendar.Made, []byte, error) {
	var out struct{ Items []calendar.Made }
	raw, err := c.do(ctx, "list-bookings", "", http.MethodGet, "/calendar/bookings", nil, &out)
	return out.Items, raw, err
}

// NewBookingLink gives the booking page a new link; the old one answers 404 from then on.
func (c *Client) NewBookingLink(ctx context.Context) (calendar.BookingPage, []byte, error) {
	var out calendar.BookingPage
	raw, err := c.do(ctx, "new-booking-link", "", http.MethodPost, "/settings/booking/link", nil, &out)
	return out, raw, err
}

// OfferTimes makes an offer of a few times for one mail and returns the block to put in it.
func (c *Client) OfferTimes(ctx context.Context, r calendar.OfferRequest) (calendar.OfferMade, []byte, error) {
	var out calendar.OfferMade
	raw, err := c.do(ctx, "offer-times", "", http.MethodPost, "/calendar/offers", r, &out)
	return out, raw, err
}

// Offer reads an offer of times the user made.
func (c *Client) Offer(ctx context.Context, link string) (calendar.OfferMade, []byte, error) {
	var out calendar.OfferMade
	raw, err := c.do(ctx, "read-offer", link, http.MethodGet, "/calendar/offers/"+url.PathEscape(link), nil, &out)
	return out, raw, err
}

// Rooms lists the rooms on the instance; book one by inviting its address.
func (c *Client) Rooms(ctx context.Context) ([]calendar.Room, []byte, error) {
	var out struct{ Items []calendar.Room }
	raw, err := c.do(ctx, "list-rooms", "", http.MethodGet, "/calendar/rooms", nil, &out)
	return out.Items, raw, err
}

// OrgCalendar reads the calendar settings for everyone; only an admin may.
func (c *Client) OrgCalendar(ctx context.Context) (calendar.OrgSettings, []byte, error) {
	var out calendar.OrgSettings
	raw, err := c.do(ctx, "get-admin-calendar", "", http.MethodGet, "/admin/calendar", nil, &out)
	return out, raw, err
}

// SetOrgCalendar sets what colleagues see of each other's calendars: details or busy; only an admin may.
func (c *Client) SetOrgCalendar(ctx context.Context, colleagues string) (calendar.OrgSettings, []byte, error) {
	var out calendar.OrgSettings
	raw, err := c.do(ctx, "set-admin-calendar", "", http.MethodPut, "/admin/calendar", map[string]string{"colleagues": colleagues}, &out)
	return out, raw, err
}

// CreateSharedCalendar makes a calendar everyone reads and the admins change; only an admin may.
func (c *Client) CreateSharedCalendar(ctx context.Context, name string) (calendar.SharedCal, []byte, error) {
	var out calendar.SharedCal
	raw, err := c.do(ctx, "create-shared-calendar", "", http.MethodPost, "/admin/calendar/shared", map[string]string{"name": name}, &out)
	return out, raw, err
}

// SetSharedCalendar shares an organisation calendar with everyone, or keeps it for the admins; only an admin may.
func (c *Client) SetSharedCalendar(ctx context.Context, id string, on bool) (calendar.SharedCal, []byte, error) {
	var out calendar.SharedCal
	raw, err := c.do(ctx, "set-shared-calendar", id, http.MethodPatch, "/admin/calendar/shared/"+url.PathEscape(id), map[string]bool{"shared": on}, &out)
	return out, raw, err
}
