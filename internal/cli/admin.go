package cli

import (
	"context"
	"fmt"

	"github.com/felixfaassen/fluyo/internal/calendar"
)

// policyCmd holds the flags of `fluyo admin booking set`.
type policyCmd struct {
	allowed, agents *string
	ahead, notice   *int
}

var adminBookingVerbs = []mailVerb{
	{name: "show", args: "", summary: "the booking policy for everyone: whether booking links are allowed, the longest window, the shortest notice and outside agents",
		example: "fluyo admin booking show", ops: []string{"get-admin-booking"}, run: (*app).adminBookingShow},
	{name: "set", args: "[--allowed=true|false] [--ahead DAYS] [--notice MINUTES] [--agents=true|false]",
		summary: "change the booking policy for everyone; flags left out keep their value. Every booking page and offer follows it at once",
		example: "fluyo admin booking set --ahead 14 --notice 240 --agents=false", ops: []string{"set-admin-booking"},
		flags: func(c *mailCmd) {
			c.policy.allowed = c.String("allowed", "", "true: people may make a booking link and offer times; false: every page and offer answers 404")
			c.policy.ahead = c.Int("ahead", -1, "longest booking window in days, 1 to 56; a person's own is cut to it")
			c.policy.notice = c.Int("notice", -1, "shortest notice in minutes; a person's own is raised to it")
			c.policy.agents = c.String("agents", "", "true: outside agents may book through the API; false: they get 403")
		}, run: (*app).adminBookingSet},
}

func (a *app) printPolicy(c *mailCmd, p calendar.Policy, raw []byte, err error) error {
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	yes := map[bool]string{true: "allowed", false: "not allowed"}
	_, err = fmt.Fprintf(a.out, "Booking links:   %s\nLongest window:  %d days\nShortest notice: %d min\nOutside agents:  %s\n",
		yes[p.Allowed], p.Ahead, p.Notice, yes[p.Agents])
	return err
}

func (a *app) adminBookingShow(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	p, raw, err := cl.BookingPolicy(ctx)
	return a.printPolicy(c, p, raw, err)
}

// boolFlag reads a checked true|false flag into dst; empty keeps dst.
func boolFlag(v string, dst *bool) {
	if v != "" {
		*dst = v == "true"
	}
}

func (a *app) adminBookingSet(ctx context.Context, c *mailCmd) error {
	f := c.policy
	for _, v := range []struct{ name, v string }{{"allowed", *f.allowed}, {"agents", *f.agents}} {
		if v.v != "" && v.v != "true" && v.v != "false" {
			return a.usageErr(c, "--%s is true or false", v.name)
		}
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	p, raw, err := cl.BookingPolicy(ctx)
	if err != nil {
		return a.printJSON(raw, err)
	}
	boolFlag(*f.allowed, &p.Allowed)
	boolFlag(*f.agents, &p.Agents)
	if *f.ahead >= 0 {
		p.Ahead = *f.ahead
	}
	if *f.notice >= 0 {
		p.Notice = *f.notice
	}
	p, raw, err = cl.SetBookingPolicy(ctx, p)
	return a.printPolicy(c, p, raw, err)
}
