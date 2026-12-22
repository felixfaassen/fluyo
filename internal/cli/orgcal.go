package cli

import (
	"context"
	"fmt"
	"text/tabwriter"

	"github.com/felixfaassen/fluyo/internal/calendar"
)

var roomVerbs = []mailVerb{
	{name: "rooms", summary: "the rooms you can book; invite a room's address to an event and it accepts a free time or declines a clash by itself",
		example: "fluyo calendar rooms", ops: []string{"list-rooms"}, run: (*app).calendarRooms},
}

var adminCalendarVerbs = []mailVerb{
	{name: "show", summary: "what colleagues see of each other's calendars, how many people have that setting, the organisation's calendars and the rooms",
		example: "fluyo admin calendar show", ops: []string{"get-admin-calendar"}, run: (*app).adminCalendarShow},
	{name: "set", args: "details|busy", nargs: 1,
		summary: "what colleagues see of each other's default calendar: details (titles, times and places) or busy (only free and busy); each calendar follows when its owner next opens the web app",
		example: "fluyo admin calendar set details", ops: []string{"set-admin-calendar"}, run: (*app).adminCalendarSet},
	{name: "new", args: "<name>", nargs: 1, summary: "make a calendar everyone reads and only the admins change, such as office closures",
		example: `fluyo admin calendar new "Office closures"`, ops: []string{"create-shared-calendar"}, run: (*app).adminCalendarNew},
	{name: "share", args: "<id> on|off", nargs: 2, summary: "share an organisation calendar with everyone, or keep it for the admins only",
		example: "fluyo admin calendar share k.b off", ops: []string{"set-shared-calendar"}, run: (*app).adminCalendarShare},
}

func init() {
	calendarVerbs = append(calendarVerbs, roomVerbs...)
}

func (a *app) calendarRooms(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	rooms, raw, err := cl.Rooms(ctx)
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	if len(rooms) == 0 {
		_, _ = fmt.Fprintln(a.out, "No rooms. The administrator makes them in Stalwart, as resources of kind room.")
		return nil
	}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	for _, r := range rooms {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", r.Name, r.Email, r.Description)
	}
	return tw.Flush()
}

func (a *app) printOrgCalendar(c *mailCmd, o calendar.OrgSettings, raw []byte, err error) error {
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	see := map[string]string{"details": "titles, times and places", "busy": "only free and busy"}[o.Colleagues]
	_, _ = fmt.Fprintf(a.out, "Colleagues see:  %s\nApplied:         %d people\nAt share limit:  %d people\n", see, o.Applied, o.AtLimit)
	_, _ = fmt.Fprintln(a.out, "\nCalendars shared with everyone:")
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	for _, x := range o.Calendars {
		state := "everyone reads it"
		if !x.Shared {
			state = "admins only"
		}
		_, _ = fmt.Fprintf(tw, "  %s\t%s\t%s\n", x.ID, x.Name, state)
	}
	if len(o.Calendars) == 0 {
		_, _ = fmt.Fprintln(tw, "  none yet; make one with fluyo admin calendar new")
	}
	_ = tw.Flush()
	_, _ = fmt.Fprintln(a.out, "\nRooms, bookable by everyone:")
	for _, r := range o.Rooms {
		_, _ = fmt.Fprintf(tw, "  %s\t%s\n", r.Name, r.Email)
	}
	if len(o.Rooms) == 0 {
		_, _ = fmt.Fprintln(tw, "  none; the administrator makes them in Stalwart")
	}
	return tw.Flush()
}

func (a *app) adminCalendarShow(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	o, raw, err := cl.OrgCalendar(ctx)
	return a.printOrgCalendar(c, o, raw, err)
}

func (a *app) adminCalendarSet(ctx context.Context, c *mailCmd) error {
	if v := c.args[0]; v != "details" && v != "busy" {
		return a.usageErr(c, "what colleagues see is details or busy")
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	o, raw, err := cl.SetOrgCalendar(ctx, c.args[0])
	return a.printOrgCalendar(c, o, raw, err)
}

func (a *app) adminCalendarNew(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	s, raw, err := cl.CreateSharedCalendar(ctx, c.args[0])
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	_, _ = fmt.Fprintf(a.out, "Made %s (%s); everyone reads it. Add events with: fluyo calendar create --calendar %s\n", s.Name, s.ID, s.ID)
	return nil
}

func (a *app) adminCalendarShare(ctx context.Context, c *mailCmd) error {
	on := c.args[1] == "on"
	if !on && c.args[1] != "off" {
		return a.usageErr(c, "share takes on or off")
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	s, raw, err := cl.SetSharedCalendar(ctx, c.args[0], on)
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	if s.Shared {
		_, _ = fmt.Fprintf(a.out, "%s: everyone reads it.\n", s.Name)
	} else {
		_, _ = fmt.Fprintf(a.out, "%s: only the admins see it.\n", s.Name)
	}
	return nil
}
