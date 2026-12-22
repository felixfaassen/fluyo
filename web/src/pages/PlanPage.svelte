<script lang="ts">
  import { untrack } from "svelte";
  import AddressField from "../components/AddressField.svelte";
  import EventDialog from "../components/EventDialog.svelte";
  import Icon from "../components/Icon.svelte";
  import TimeGrid, { type Block, type Col, type Look } from "../components/TimeGrid.svelte";
  import { api, type Address, type ApiError, type CalEvent, type Free, type Period } from "../lib/api";
  import { addDays, clock, dateValue, dayTitle, fromDateValue, gridHours, sameDay, slotText, startOfDay, timeSpan, within, zone } from "../lib/calendar";
  import { announce, go, handle, pageKeys, route, session } from "../lib/state.svelte";

  // Plan a meeting, row 2 of the Calendar canvas: pick colleagues, see their days side by side, and take a
  // time that is free for everyone (find-free-time), then send the invitations. The address can carry
  // who, the title and the day (/calendar/plan?with=a@x,b@x&title=…&day=2026-12-10).
  const q = untrack(() => new URLSearchParams(route.search));
  let title = $state(q.get("title") ?? "");
  let minutes = $state(60);
  let people = $state<Address[]>((q.get("with") ?? "").split(",").filter(Boolean).map((email) => ({ email })));
  let bad = $state<string[]>([]);
  let typed = $state("");
  let known = $state<Address[]>([]);
  let shown = $state(fromDateValue(q.get("day") ?? "") ?? startOfDay(new Date()));
  // The first day the free times are looked for from; days shown later than two weeks on move it.
  let from = $state(untrack(() => shown));
  function show(d: Date) {
    shown = d;
    if (d < from || d >= addDays(from, 14)) from = d;
  }
  let free = $state<Free | null>(null);
  let error = $state<ApiError | null>(null);
  let loading = $state(false);
  let picked = $state<Period | null>(null);
  let sending = $state(false);
  let problem = $state("");
  let more = $state(false);
  let field = $state<AddressField>();

  $effect(() => {
    api.composeInfo().then((i) => {
      known = i.people ?? [];
      // People from the address (?with=) come as addresses alone: give them their names.
      people = untrack(() => people).map((a) => a.name ? a : { ...a, name: known.find((k) => k.email.toLowerCase() === a.email.toLowerCase())?.name });
    }, handle);
  });

  // The free times from the shown day on, for two weeks, and everyone's busy time in them.
  $effect(() => {
    const emails = people.map((a) => a.email);
    const [len, day] = [minutes, from];
    if (!emails.length) return void ([free, picked, error] = [null, null, null]);
    const ctrl = new AbortController();
    const t = setTimeout(() => {
      const now = new Date();
      const after = sameDay(day, now) || day < now ? now : day;
      loading = true;
      api.freeTime({ people: emails, after, before: addDays(startOfDay(after), 14), minutes: len, timeZone: zone() }, ctrl.signal).then(
        (f) => {
          [free, error, loading] = [f, null, false];
          const first = f.slots?.[0];
          if (!picked || !fits(picked, f)) picked = first ? cut(first) : null;
          if (picked && !sameDay(new Date(picked.start), shown)) shown = startOfDay(new Date(picked.start));
        },
        (err) => {
          if (ctrl.signal.aborted) return;
          [error, loading, free] = [handle(err), false, null];
        },
      );
    }, 300);
    return () => {
      clearTimeout(t);
      ctrl.abort();
    };
  });
  /** A free period cut to the meeting's length from its start. */
  const cut = (p: Period): Period => ({ start: p.start, end: new Date(new Date(p.start).getTime() + minutes * 60_000).toISOString() });
  const fits = (p: Period, f: Free) => (f.slots ?? []).some((x) => new Date(x.start) <= new Date(p.start) && new Date(x.end) >= new Date(p.end));

  const suggestions = $derived((free?.slots ?? []).slice(0, 3).map(cut));
  const dayFree = $derived((free?.slots ?? []).filter((p) => sameDay(new Date(p.start), shown)));
  const words = ["", "", "both", "all three", "all four", "all five", "all six", "all seven", "all eight", "all nine", "all ten"];
  const everyone = $derived(words[people.length + 1] ?? `all ${people.length + 1}`);
  const same = (a: string, b: string) => a.toLowerCase() === b.toLowerCase();
  const nameOf = (email: string) => (people.find((a) => same(a.email, email))?.name || known.find((a) => same(a.email, email))?.name || email);
  const firstOf = (email: string) => nameOf(email).split(/[\s@]/)[0];

  const looks: Look[] = ["c0", "c1", "c2", "c3", "c4"];
  const cols = $derived.by((): Col[] => {
    const list = free?.people ?? [{ email: session.user, busy: [] }, ...people.map((a) => ({ email: a.email, busy: [] }))];
    return list.map((p, i) => {
      const self = i === 0;
      const busy: Block[] = (p.busy ?? []).flatMap((b, j) => {
        const w = within(new Date(b.start), new Date(b.end), shown);
        if (!w) return [];
        const t = b.title || "Busy";
        return [{ key: `${p.email}-${j}`, title: t, time: timeSpan(new Date(b.start), new Date(b.end)), s: w.s, e: w.e, look: self ? "own" : looks[(i - 1) % 5], lock: !b.title, label: `${nameOf(p.email)}: ${t}, ${timeSpan(new Date(b.start), new Date(b.end))}` }];
      });
      const w = picked ? within(new Date(picked.start), new Date(picked.end), shown) : null;
      const pick: Block[] = w && picked ? [{ key: `${p.email}-pick`, title: title || "New meeting", time: timeSpan(new Date(picked.start), new Date(picked.end)), s: w.s, e: w.e, look: "pick", label: `The picked time, ${slotText(picked)}` }] : [];
      return {
        key: p.email, label: self ? "You" : nameOf(p.email),
        head: { kind: "person", name: firstOf(p.email), person: nameOf(p.email), sub: self ? "You" : "Colleague", self, dot: self ? "own" : looks[(i - 1) % 5] },
        allday: [], lanes: [{ key: "busy", blocks: [...busy, ...pick] }],
      };
    });
  });
  const span = $derived(gridHours(cols.flatMap((c) => c.lanes.flatMap((l) => l.blocks))));

  function pickAt(h: number) {
    const start = new Date(shown.getFullYear(), shown.getMonth(), shown.getDate(), Math.floor(h), Math.round((h % 1) * 60));
    picked = { start: start.toISOString(), end: new Date(start.getTime() + minutes * 60_000).toISOString() };
    announce(free && fits(picked, free) ? `Picked ${slotText(picked)}: everyone is free.` : `Picked ${slotText(picked)}: not everyone is free then.`);
  }

  async function send() {
    field?.commit();
    if (!title.trim()) return void (problem = "Give the meeting a title.");
    if (!people.length) return void (problem = "Add at least one colleague.");
    if (!picked) return void (problem = "Pick a time.");
    [problem, sending] = ["", true];
    try {
      const e = await api.createEvent({ title: title.trim(), start: picked.start, end: picked.end, timeZone: zone(), attendees: people });
      announce("Sent. The invitations go out by mail.");
      opened(e);
    } catch (err) {
      handle(err);
      problem = "Not sent. Fluyo could not reach the calendar; try again in a moment.";
    } finally {
      sending = false;
    }
  }
  const opened = (e: CalEvent) => go(`/calendar?${new URLSearchParams({ view: "day", date: dateValue(new Date(e.start)), event: e.id })}`);

  $effect(() => {
    pageKeys.keys = {
      ArrowLeft: () => show(addDays(shown, -1)),
      ArrowRight: () => show(addDays(shown, 1)),
    };
    return () => (pageKeys.keys = null);
  });
</script>

<div class="wide">
  <header class="titles">
    <a href="/calendar" class="back focus" data-back onclick={(e) => { e.preventDefault(); go("/calendar"); }}><Icon name="back" />Calendar</a>
    <h1 class="t-display-xl page-title">Plan a meeting</h1>
    <p class="muted">Pick colleagues, see their days side by side, and take a time that is free for everyone.</p>
  </header>
  <div class="split">
    <form class="card form" onsubmit={(e) => { e.preventDefault(); void send(); }}>
      <label class="t-small label" for="plan-title">Title</label>
      <input id="plan-title" bind:value={title} class="input focus" autocomplete="off" placeholder="What is it about?" />
      <span class="t-small label" id="plan-len">How long</span>
      <div role="group" aria-labelledby="plan-len" class="seg">
        {#each [[30, "30 min"], [45, "45 min"], [60, "1 hour"], [90, "1½ hours"]] as [m, t] (m)}
          <button type="button" class="segbtn press focus" class:on={minutes === m} aria-pressed={minutes === m} onclick={() => (minutes = m as number)}>{t}</button>
        {/each}
      </div>
      <div class="who">
        <AddressField bind:this={field} id="plan-people" label="Who" bind:list={people} bind:bad bind:typed people={known} taken={people} placeholder="Add a colleague" />
      </div>
      {#if people.length}
        <span class="t-small label">{loading && !free ? "Looking for free times…" : suggestions.length ? `Times that suit ${everyone}` : error ? "" : `No time in the next two weeks suits ${everyone}`}</span>
        {#if error}<p class="t-small problem" role="alert">Fluyo could not find their free time. A colleague must have an account here; check the addresses.</p>{/if}
        <div class="slots" role="radiogroup" aria-label="Free times">
          {#each suggestions as p (p.start)}
            {@const on = picked?.start === p.start && picked?.end === p.end}
            <button type="button" role="radio" aria-checked={on} class="slot press focus" class:on onclick={() => { picked = p; shown = startOfDay(new Date(p.start)); }} data-testid="slot">
              <span class="col"><span class="t-ui strong">{slotText(p)}</span><span class="t-small muted">Everyone free</span></span>
              {#if on}<Icon name="check" />{/if}
            </button>
          {/each}
        </div>
      {/if}
      {#if problem}<p class="t-small problem" role="alert">{problem}</p>{/if}
      <div class="actions">
        <button type="submit" class="btn btn-primary btn-l press focus" disabled={sending}><Icon name="check" />Send invitations</button>
        <button type="button" class="btn btn-l press focus" onclick={() => (more = true)}>More options</button>
      </div>
    </form>
    <section class="day" aria-labelledby="plan-day-h">
      <div class="dayhead">
        <button type="button" class="round press focus" aria-label="Previous day" onclick={() => show(addDays(shown, -1))}><Icon name="prev" class="icon-m" /></button>
        <h2 id="plan-day-h" class="t-display-s">{dayTitle(shown)}</h2>
        <button type="button" class="round press focus" aria-label="Next day" onclick={() => show(addDays(shown, 1))}><Icon name="next" class="icon-m" /></button>
      </div>
      {#if people.length && free}
        <p class="t-small muted end">{dayFree.length ? `Free for ${everyone}: ${dayFree.map((p) => `${clock(new Date(p.start))}–${clock(new Date(p.end))}`).join(", ")}` : `No free time for ${everyone} on this day.`}</p>
      {/if}
      <TimeGrid {cols} from={span.from} to={span.to} label={`${dayTitle(shown)}, side by side`} onpick={(_, h) => pickAt(h)} />
      <p class="t-small muted">Click a free time in the grid to pick it yourself. A private event shows as Busy; Fluyo never shows its title here.</p>
    </section>
  </div>
</div>

{#if more}
  <EventDialog start={picked ? new Date(picked.start) : new Date(shown.getFullYear(), shown.getMonth(), shown.getDate(), 9)}
    end={picked ? new Date(picked.end) : new Date(shown.getFullYear(), shown.getMonth(), shown.getDate(), 10)}
    people={people} calendarName={session.user} onclose={() => (more = false)} onsaved={(e) => { more = false; opened(e); }} />
{/if}

<style>
  .wide { max-width: var(--decide-max); margin: 0 auto; display: flex; flex-direction: column; gap: var(--space-8); }
  .titles { display: flex; flex-direction: column; gap: var(--space-1); }
  .split { display: flex; flex-wrap: wrap; gap: var(--space-6); align-items: flex-start; }
  .form { flex: 1 1 var(--decide-col-min); display: flex; flex-direction: column; gap: var(--space-2); padding: var(--space-6) var(--space-7); }
  .day { flex: 999 1 var(--page-basis); min-width: 0; display: flex; flex-direction: column; gap: var(--space-3); }
  .label { margin-top: var(--space-3); color: var(--label); font-weight: var(--body-strong-weight); }
  .input { min-height: var(--control-l); padding: 0 var(--space-3); border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); background: var(--surface); color: var(--ink); font: inherit; outline: none; }
  .seg { display: flex; padding: calc(var(--space-1) - var(--hairline)); border-radius: var(--radius-pill); background: var(--surface-chip); }
  .segbtn { flex: 1 1 auto; white-space: nowrap; min-height: calc(var(--control-l) - var(--space-2)); padding: 0 var(--space-3); border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: var(--ink); font-size: var(--small-size); font-weight: var(--ui-weight); cursor: pointer; }
  .segbtn.on { background: var(--surface); font-weight: var(--body-strong-weight); box-shadow: var(--shadow-raised); }
  .who { margin-top: var(--space-3); }
  .who :global(.field) { border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); padding: var(--space-1) var(--space-3); }
  .slots { display: flex; flex-direction: column; gap: var(--space-2); }
  .slot {
    display: flex; align-items: center; gap: var(--space-3); padding: var(--space-3) var(--space-4); text-align: left;
    border: var(--hairline) solid var(--border-control); border-radius: var(--radius-row); background: var(--surface); color: var(--ink); cursor: pointer;
  }
  .slot.on { background: var(--accent-tint); border-color: var(--accent); color: var(--accent-ink); }
  .col { display: flex; flex-direction: column; flex: 1; }
  .strong { font-weight: var(--body-strong-weight); }
  .problem { padding: var(--space-2) var(--space-4); border-radius: var(--radius-row); background: var(--status-error-bg); color: var(--status-error-fg); }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); margin-top: var(--space-4); }
  .dayhead { display: flex; align-items: center; gap: var(--space-3); }
  .round { width: var(--control-l); height: var(--control-l); display: flex; align-items: center; justify-content: center; padding: 0; border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: var(--ink); cursor: pointer; }
  .end { text-align: right; }
</style>
