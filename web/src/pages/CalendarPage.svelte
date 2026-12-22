<script lang="ts">
  import { untrack } from "svelte";
  import { MediaQuery } from "svelte/reactivity";
  import tokens from "../design/tokens.json";
  import EventDialog from "../components/EventDialog.svelte";
  import EventPanel from "../components/EventPanel.svelte";
  import Icon from "../components/Icon.svelte";
  import States from "../components/States.svelte";
  import TimeGrid, { type Block, type Col, type Look } from "../components/TimeGrid.svelte";
  import { api, type Address, type ApiError, type CalEvent, type Calendar, type Room } from "../lib/api";
  import {
    dateValue, dayTitle, daysOf, fromDateValue, gridHours, me, rangeOf, sameDay, startOfDay, step, timeSpan, weekNumber, weekSpan, within, type View,
  } from "../lib/calendar";
  import { andList } from "../lib/format";
  import { go, handle, live, pageKeys, replace, route, session } from "../lib/state.svelte";

  // The calendar, row 1 of the Calendar canvas: your week or one day in a time grid, with colleagues' calendars
  // that are shared with you switchable beside it. A colleague's private event is a Busy block. The
  // address holds the view, the day and the open event (/calendar?view=day&date=2026-12-09&event=<id>).
  const breakpoint = tokens.layout.tokens.find((t) => t.name === "breakpoint-phone")?.value;
  // On a phone the day is one column with colleagues as narrow bars, under a strip of the week's days.
  const small = new MediaQuery(`max-width: ${breakpoint ?? "0"}`);
  const phone = small.current;
  const s = $derived.by(() => {
    const p = new URLSearchParams(route.search);
    const v = p.get("view");
    return {
      view: (v === "day" || v === "week" ? v : phone ? "day" : "week") as View,
      date: fromDateValue(p.get("date") ?? "") ?? startOfDay(new Date()),
      event: p.get("event") ?? "",
    };
  });
  const hrefOf = (view: View, date: Date, event = "") => {
    const p = new URLSearchParams({ view, date: dateValue(date) });
    if (event) p.set("event", event);
    return `/calendar?${p}`;
  };
  const move = (view: View, date: Date) => replace(hrefOf(view, date));

  // Beside yours: the owners of the calendars shared with you, the organisation's calendars one by one,
  // and the rooms. Colleagues and the organisation's calendars start on, rooms off; who is switched
  // off (and which rooms on) is kept on this device.
  const OFF = "fluyo-calendar-off", ROOMS = "fluyo-calendar-rooms";
  const stored = (key: string) => {
    try {
      const v = JSON.parse(localStorage.getItem(key) ?? "[]");
      return Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : [];
    } catch {
      return []; // a damaged value: the default again
    }
  };
  let off = $state<string[]>(stored(OFF));
  let roomsOn = $state<string[]>(stored(ROOMS));
  const flip = (list: string[], x: string) => (list.includes(x) ? list.filter((y) => y !== x) : [...list, x]);
  function toggle(c: { key: string; room?: string }) {
    if (c.room) {
      roomsOn = flip(roomsOn, c.room);
      localStorage.setItem(ROOMS, JSON.stringify(roomsOn));
    } else {
      off = flip(off, c.key);
      localStorage.setItem(OFF, JSON.stringify(off));
    }
  }

  let calendars = $state<Calendar[]>([]);
  let events = $state<CalEvent[]>([]);
  let loading = $state(true);
  let error = $state<ApiError | null>(null);
  let version = $state(0);
  let now = $state(new Date());
  $effect(() => {
    const t = setInterval(() => (now = new Date()), 60_000);
    return () => clearInterval(t);
  });

  let rooms = $state<Room[]>([]);
  $effect(() => {
    void version;
    api.calendars().then((c) => (calendars = c), (err) => (error = handle(err)));
  });
  // The rooms, once: an instance without them, or an older server, leaves the row as it was.
  $effect(() => {
    api.rooms().then((r) => (rooms = r), () => {});
  });
  // A room switched on shows when it is booked: its busy time, from the free-time call.
  let roomBusy = $state<Record<string, CalEvent[]>>({});
  $effect(() => {
    const { after, before } = rangeOf(s.view, s.date);
    const want = rooms.map((r) => r.email).filter((m) => roomsOn.includes(m));
    void version;
    if (!want.length) return void (roomBusy = {});
    const ctrl = new AbortController();
    api.freeTime({ people: want, after, before, minutes: 15 }, ctrl.signal).then((f) => {
      roomBusy = Object.fromEntries((f.people ?? []).map((p) => [p.email.toLowerCase(),
        (p.busy ?? []).map((b, i): CalEvent => ({ id: `${p.email}#${i}`, calendarIds: null, title: "", start: b.start, end: b.end, privacy: "public" }))]));
    }, (err) => {
      if (!ctrl.signal.aborted) handle(err);
    });
    return () => ctrl.abort();
  });
  $effect(() => {
    const { after, before } = rangeOf(s.view, s.date);
    void version;
    const ctrl = new AbortController();
    loading = true;
    api.events(after, before, ctrl.signal).then(
      (es) => ([events, error, loading] = [es, null, false]),
      (err) => {
        if (!ctrl.signal.aborted) [error, loading] = [handle(err), false];
      },
    );
    return () => ctrl.abort();
  });

  const mineIds = $derived(new Set(calendars.filter((c) => c.mine).map((c) => c.id)));
  const own = (e: CalEvent) => (e.calendarIds ?? []).some((id) => mineIds.has(id)) || !calendars.length;
  const defaultCal = $derived(calendars.find((c) => c.mine && c.default) ?? calendars.find((c) => c.mine));
  // One colleague per owner, one organisation calendar per calendar, then the rooms, in the order
  // they come, each with a tint of its own.
  type Beside = { key: string; ids: Set<string>; look: Look; name: string; short: string; sub: string; room?: string };
  const colleagues = $derived.by(() => {
    const out: Beside[] = [];
    const look = () => `c${out.length % 5}` as Look;
    for (const c of calendars.filter((x) => !x.mine)) {
      const key = c.org ? c.id : c.owner;
      const o = out.find((x) => x.key === key);
      if (o) o.ids.add(c.id);
      else if (c.org) out.push({ key, ids: new Set([c.id]), look: look(), name: c.name, short: c.name, sub: "Shared with everyone" });
      else out.push({ key, ids: new Set([c.id]), look: look(), name: fullName(c.owner), short: nameOf(c.owner), sub: "Shared with you" });
    }
    for (const r of rooms) out.push({ key: `room:${r.email}`, ids: new Set(), look: look(), name: r.name, short: r.name, sub: "Room", room: r.email });
    return out;
  });
  const isOn = (c: Beside) => (c.room ? roomsOn.includes(c.room) : !off.includes(c.key));
  const beside = $derived(colleagues.filter(isOn));
  const theirsOf = (c: Beside) => (c.room ? roomBusy[c.room] ?? [] : events.filter((e) => (e.calendarIds ?? []).some((id) => c.ids.has(id))));
  // Names for the addresses: from the people Fluyo knows, else the part before the @.
  let known = $state<Address[]>([]);
  $effect(() => {
    api.composeInfo().then((i) => (known = i.people ?? []), handle);
  });
  const fullName = (owner: string) => known.find((a) => a.email.toLowerCase() === owner.toLowerCase())?.name || owner;
  const nameOf = (owner: string) => fullName(owner).split(/[\s@]/)[0].replace(/^./, (x) => x.toUpperCase());

  const weekend = $derived(events.some((e) => own(e) && [0, 6].includes(new Date(e.start).getDay())));
  const days = $derived(daysOf(s.view, s.date, weekend));

  function blockOf(e: CalEvent, day: Date, look: Look, linked: boolean): Block | null {
    if (e.allDay) return null;
    const [start, end] = [new Date(e.start), new Date(e.end)];
    const w = within(start, end, day);
    if (!w) return null;
    const hidden = !e.title;
    const title = e.title || "Busy";
    const lock = e.privacy === "private" || hidden;
    const time = `${timeSpan(start, end)}${e.location ? ` · ${e.location}` : ""}`;
    return {
      key: `${e.id}@${dateValue(day)}`, title, time, s: w.s, e: w.e, look, lock, selected: e.id === s.event,
      href: linked && !hidden ? hrefOf(s.view, s.date, e.id) : undefined,
      label: `${title}, ${dayTitle(start)}, ${timeSpan(start, end)}${lock ? ", private" : ""}`,
    };
  }
  function ownLook(e: CalEvent): Look {
    if (e.privacy === "private") return "priv";
    const m = me(e, session.user);
    return m && !m.organizer && m.status === "needs-action" ? "tent" : "own";
  }
  const ownEvents = $derived(events.filter(own));
  const blocks = (list: CalEvent[], day: Date, look: (e: CalEvent) => Look, linked: boolean) =>
    list.map((e) => blockOf(e, day, look(e), linked)).filter((b): b is Block => !!b);
  const alldayOf = (list: CalEvent[], day: Date, look: (e: CalEvent) => Look) =>
    list.filter((e) => e.allDay && within(new Date(e.start), new Date(e.end), day)).map((e) => ({ key: e.id, title: e.title || "Busy", look: look(e) }));

  const nowHours = $derived(now.getHours() + now.getMinutes() / 60);
  const cols = $derived.by((): Col[] => {
    if (s.view === "week" || small.current) {
      return days.map((d) => {
        const today = sameDay(d, now);
        return {
          key: dateValue(d), label: dayTitle(d), today, now: today ? nowHours : null,
          head: { kind: "day", dow: d.toLocaleDateString("en-GB", { weekday: "short" }), num: String(d.getDate()), today },
          allday: [...alldayOf(ownEvents, d, ownLook), ...beside.flatMap((c) => alldayOf(theirsOf(c), d, () => c.look).map((a) => ({ ...a, key: `${c.key}:${a.key}`, title: `${c.short}: ${a.title}` })))],
          lanes: [
            { key: "me", blocks: blocks(ownEvents, d, ownLook, true) },
            ...beside.map((c) => ({ key: c.key, bar: true, blocks: blocks(theirsOf(c), d, () => c.look, false) })),
          ],
        };
      });
    }
    const d = days[0];
    const today = sameDay(d, now);
    return [
      { key: "me", label: `You, ${session.user}`, today, now: today ? nowHours : null, head: { kind: "person", name: nameOf(session.user), person: fullName(session.user), sub: "You", self: true, dot: "own" },
        allday: alldayOf(ownEvents, d, ownLook), lanes: [{ key: "me", blocks: blocks(ownEvents, d, ownLook, true) }] },
      ...beside.map((c): Col => {
        const theirs = theirsOf(c);
        return {
          key: c.key, label: c.name, today, now: today ? nowHours : null, head: { kind: "person", name: c.short, person: c.name, sub: c.sub, self: false, dot: c.look },
          allday: alldayOf(theirs, d, () => c.look), lanes: [{ key: c.key, blocks: blocks(theirs, d, () => c.look, !c.room) }],
        };
      }),
    ];
  });
  const span = $derived(gridHours(cols.flatMap((c) => c.lanes.flatMap((l) => l.blocks))));

  const title = $derived(s.view === "week" ? `Week ${weekNumber(days[0])}` : dayTitle(days[0]));
  const sub = $derived(
    s.view === "week"
      ? `${weekSpan(days)}.${beside.length ? ` ${andList(beside.map((c) => c.short))} beside yours, as narrow bars.` : ""}`
      : beside.length ? `${andList(["You", ...beside.map((c) => c.short)])} ${small.current ? "beside each other." : "side by side."}` : "Your day.",
  );

  // The open event: from the list when it is there, then read whole.
  let open = $state<CalEvent | null>(null);
  $effect(() => {
    const id = s.event;
    void version;
    if (!id) return void (open = null);
    open = untrack(() => events.find((e) => e.id === id) ?? (open?.id === id ? open : null));
    api.event(id).then((e) => s.event === id && (open = e), (err) => {
      handle(err);
      if (s.event === id && !open) replace(hrefOf(s.view, s.date));
    });
  });
  const openCal = $derived(open ? calendars.find((c) => (open?.calendarIds ?? []).includes(c.id)) : undefined);

  // New event and Edit: the dialog, with the time it starts from.
  let dialog = $state<{ event: CalEvent | null; start: Date; end: Date } | null>(null);
  function create(start?: Date) {
    const d = s.date;
    const base = start ?? (sameDay(d, now) ? new Date(now.getFullYear(), now.getMonth(), now.getDate(), now.getHours() + 1) : new Date(d.getFullYear(), d.getMonth(), d.getDate(), 9));
    dialog = { event: null, start: base, end: new Date(base.getTime() + 3_600_000) };
  }
  function saved(e: CalEvent) {
    dialog = null;
    version++;
    const d = new Date(e.start);
    go(hrefOf(s.view, days.some((x) => sameDay(x, d)) ? s.date : startOfDay(d), e.id));
  }
  function changed(e: CalEvent | null) {
    version++;
    if (!e) replace(hrefOf(s.view, s.date));
    else open = e;
  }
  const close = () => go(hrefOf(s.view, s.date));
  const pick = (c: Col, h: number) => {
    const d = s.view === "week" ? (fromDateValue(c.key) ?? s.date) : s.date;
    create(new Date(d.getFullYear(), d.getMonth(), d.getDate(), Math.floor(h), Math.round((h % 1) * 60)));
  };

  // The keys of the calendar: ← → a week or day, t today, d and w the view, n a new event.
  $effect(() => {
    pageKeys.keys = {
      ArrowLeft: () => move(s.view, step(s.view, s.date, -1)),
      ArrowRight: () => move(s.view, step(s.view, s.date, 1)),
      t: () => move(s.view, startOfDay(new Date())),
      d: () => move("day", s.date),
      w: () => move("week", s.date),
      n: () => create(),
    };
    return () => (pageKeys.keys = null);
  });
  $effect(() => {
    live.text = `${title}. ${sub}`;
  });
</script>

<div class="wide">
  <header class="header">
    <div class="titles">
      <h1 class="t-display-xl page-title">{title}</h1>
      <p class="muted">{sub}</p>
    </div>
    <div class="controls calendar-controls">
      <button type="button" class="btn btn-l press focus" aria-keyshortcuts="t" onclick={() => move(s.view, startOfDay(new Date()))}>Today</button>
      <button type="button" class="round press focus" aria-label={s.view === "week" ? "Previous week" : "Previous day"} aria-keyshortcuts="ArrowLeft" onclick={() => move(s.view, step(s.view, s.date, -1))}><Icon name="prev" class="icon-m" /></button>
      <button type="button" class="round press focus" aria-label={s.view === "week" ? "Next week" : "Next day"} aria-keyshortcuts="ArrowRight" onclick={() => move(s.view, step(s.view, s.date, 1))}><Icon name="next" class="icon-m" /></button>
      <div role="group" aria-label="View" class="seg">
        <button type="button" class="segbtn press focus" class:on={s.view === "day"} aria-pressed={s.view === "day"} aria-keyshortcuts="d" onclick={() => move("day", s.date)}>Day</button>
        <button type="button" class="segbtn press focus" class:on={s.view === "week"} aria-pressed={s.view === "week"} aria-keyshortcuts="w" onclick={() => move("week", s.date)}>Week</button>
      </div>
      <button type="button" class="btn btn-primary btn-l press focus" aria-keyshortcuts="n" onclick={() => create()} data-testid="new-event"><Icon name="plus" />New event</button>
    </div>
  </header>

  {#if small.current && s.view === "day"}
    <nav aria-label="Days of the week" class="strip">
      {#each daysOf("week", s.date, true) as d (d.getTime())}
        {@const on = sameDay(d, s.date)}
        <button type="button" class="stripday press focus" class:on aria-current={on ? "date" : undefined} aria-label={dayTitle(d)} onclick={() => move("day", d)}>
          <span class="t-caption">{d.toLocaleDateString("en-GB", { weekday: "narrow" })}</span>
          <span class="t-ui strong">{d.getDate()}</span>
          <span class="mark" class:has={ownEvents.some((e) => within(new Date(e.start), new Date(e.end), d))} aria-hidden="true"></span>
        </button>
      {/each}
    </nav>
  {/if}

  <div class="beside">
    <span class="t-small muted">Beside yours</span>
    {#each colleagues as c (c.key)}
      {@const on = isOn(c)}
      <button type="button" class="person press focus" class:on aria-pressed={on} onclick={() => toggle(c)} data-kind={c.room ? "room" : c.sub === "Shared with everyone" ? "org" : "person"}>
        <span class="tick {on ? c.look : ''}" aria-hidden="true">{#if on}<Icon name="check" />{/if}</span>{c.name}
      </button>
    {:else}
      <span class="t-small muted">No colleague shares a calendar with you yet.</span>
    {/each}
    <a href="/calendar/plan" class="add press focus" onclick={(e) => { e.preventDefault(); go("/calendar/plan"); }}><Icon name="plus" />Add a colleague</a>
  </div>

  {#if error && !events.length}
    <States title="The calendar did not load" text="Fluyo could not reach the calendar. Your events are safe. Try again in a moment." {error} onretry={() => version++} />
  {:else}
    <div aria-busy={loading}>
      <TimeGrid {cols} from={span.from} to={span.to} label={title} onpick={(c, h) => pick(c, h)} />
    </div>
    <p class="legend t-small muted">
      <span class="key-item"><span class="swatch own" aria-hidden="true"></span>Yours</span>
      <span class="key-item"><span class="swatch tent" aria-hidden="true"></span>Invited, not answered</span>
      <span class="key-item"><Icon name="lock" />Private: colleagues see Busy</span>
      <span>{s.view === "week" ? "Hover a colleague’s bar for its title." : "Click an empty time to plan an event there."}</span>
    </p>
  {/if}
</div>

{#if open}
  <EventPanel event={open} editable={!!openCal?.mine && !openCal.readOnly} owner={openCal?.owner ?? ""} onclose={close}
    onedit={() => open && (dialog = { event: open, start: new Date(open.start), end: new Date(open.end) })} onchanged={changed} />
{/if}
{#if dialog}
  <EventDialog event={dialog.event} start={dialog.start} end={dialog.end} calendarName={defaultCal?.name ?? session.user}
    onclose={() => (dialog = null)} onsaved={saved} />
{/if}

<style>
  .wide { max-width: var(--decide-max); margin: 0 auto; display: flex; flex-direction: column; gap: var(--space-6); }
  .header { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: var(--space-4) var(--space-6); }
  .titles { display: flex; flex-direction: column; gap: var(--space-1); min-width: 0; }
  .controls { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .round {
    width: var(--control-l); height: var(--control-l); display: flex; align-items: center; justify-content: center; padding: 0;
    border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); background: transparent; color: var(--ink); cursor: pointer;
  }
  .seg { display: inline-flex; padding: calc(var(--space-1) - var(--hairline)); border-radius: var(--radius-pill); background: var(--surface-chip); }
  .segbtn {
    min-height: calc(var(--control-l) - var(--space-2)); padding: 0 var(--space-4); border: var(--hairline) solid transparent; border-radius: var(--radius-pill);
    background: transparent; color: var(--ink); font-size: var(--small-size); font-weight: var(--ui-weight); cursor: pointer;
  }
  .segbtn.on { background: var(--surface); font-weight: var(--body-strong-weight); box-shadow: var(--shadow-raised); }
  .beside { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-3); }
  .person {
    display: inline-flex; align-items: center; gap: var(--space-2); min-height: var(--control-m); padding: 0 var(--space-4) 0 var(--space-2);
    border: var(--hairline) solid var(--border); border-radius: var(--radius-pill); background: transparent; color: var(--muted);
    font-size: var(--small-size); font-weight: var(--ui-weight); cursor: pointer;
  }
  .person.on { background: var(--surface); border-color: var(--border-control); color: var(--ink); }
  .tick { width: var(--avatar-xs); height: var(--avatar-xs); border-radius: 50%; display: inline-flex; align-items: center; justify-content: center; background: var(--surface-chip); }
  .tick.c0 { background: var(--avatar-green); color: var(--avatar-green-ink); }
  .tick.c1 { background: var(--avatar-warm); color: var(--avatar-warm-ink); }
  .tick.c2 { background: var(--avatar-teal); color: var(--avatar-teal-ink); }
  .tick.c3 { background: var(--avatar-blue); color: var(--avatar-blue-ink); }
  .tick.c4 { background: var(--avatar-slate); color: var(--avatar-slate-ink); }
  .add {
    display: inline-flex; align-items: center; gap: var(--space-2); min-height: var(--control-m); padding: 0 var(--space-3);
    border: var(--hairline) solid transparent; border-radius: var(--radius-pill); text-decoration: none; font-size: var(--small-size); font-weight: var(--ui-weight);
  }
  .strip { display: grid; grid-template-columns: repeat(7, minmax(0, 1fr)); gap: var(--space-1); }
  .stripday {
    display: flex; flex-direction: column; align-items: center; gap: var(--hairline); padding: var(--space-2) 0;
    border: var(--hairline) solid transparent; border-radius: var(--radius-row); background: transparent; color: var(--ink); cursor: pointer;
  }
  .stripday.on { background: var(--accent); color: var(--on-accent); }
  .stripday .strong { font-weight: var(--body-strong-weight); }
  .mark { width: var(--dot); height: var(--dot); border-radius: 50%; }
  .mark.has { background: currentColor; }
  .legend { display: flex; flex-wrap: wrap; gap: var(--space-2) var(--space-5); }
  .key-item { display: inline-flex; align-items: center; gap: var(--space-2); }
  .swatch { width: var(--space-4); height: var(--space-3); border-radius: var(--space-1); }
  .swatch.own { background: var(--accent-tint); }
  .swatch.tent { border: var(--hairline) dashed var(--border-dashed); }
</style>
