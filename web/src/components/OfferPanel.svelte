<script lang="ts">
  import { untrack } from "svelte";
  import { MediaQuery } from "svelte/reactivity";
  import tokens from "../design/tokens.json";
  import TimeGrid, { type Block, type Col, type Look } from "./TimeGrid.svelte";
  import Icon from "./Icon.svelte";
  import { api, type Address, type OfferMade, type Period } from "../lib/api";
  import { city, lengthLabel } from "../lib/booking";
  import { addDays, daysOf, gridHours, sameDay, startOfDay, startOfWeek, timeSpan, weekNumber, within, zone } from "../lib/calendar";
  import { merged, offerLengths, slotsOf } from "../lib/offertime";
  import { session } from "../lib/state.svelte";

  // Offer times, row 7 of the Calendar canvas: your week beside the mail, with your busy time and that of
  // colleagues among the recipients. Drag in free time to draw a block; a block longer than the
  // length splits into options of that length; a click on an option takes it out. Insert makes the
  // offer and hands its block to the mail. A phone shows one day at a time, under a strip of the week.
  let { to, subject, starts = [], length = 30, oninsert, onclose }: {
    to: Address[];
    subject: string;
    starts?: Date[];
    length?: number;
    oninsert: (made: OfferMade) => void;
    onclose: () => void;
  } = $props();

  const now = new Date();
  let minutes = $state(untrack(() => length));
  let picks = $state<Date[]>(untrack(() => starts.filter((d) => d > now)));
  let shown = $state(untrack(() => (picks[0] ? startOfDay(picks[0]) : startOfDay(now))));
  let draft = $state<{ day: Date; s: number; e: number } | null>(null);
  let people = $state<{ email: string; busy: Period[] }[]>([]);
  let loadError = $state(false);
  let sending = $state(false);
  let problem = $state("");
  const small = new MediaQuery(`max-width: ${tokens.layout.tokens.find((t) => t.name === "breakpoint-phone")?.value ?? "0"}`);
  const phone = $derived(small.current);

  const domain = (a: string) => a.split("@")[1]?.toLowerCase() ?? "";
  // Colleagues are recipients on the signed-in person's own domain; their busy time shows beside yours.
  const colleagues = $derived(to.filter((a) => domain(a.email) === domain(session.user) && a.email.toLowerCase() !== session.user.toLowerCase()));
  const guest = $derived(to.find((a) => !colleagues.includes(a)) ?? to[0]);
  const guestFirst = $derived((guest?.name || guest?.email || "they").split(/[\s@]/)[0]);
  const week = $derived(startOfWeek(shown));

  // Busy time of the week shown: yours and each colleague's in one request. A colleague Fluyo does not
  // know drops out, and the week shows your own time alone.
  $effect(() => {
    const [after, emails] = [week, colleagues.map((a) => a.email)];
    const ctrl = new AbortController();
    const q = (list: string[]) => api.freeTime({ people: list, after, before: addDays(after, 7), minutes: untrack(() => minutes), timeZone: zone() }, ctrl.signal);
    q(emails)
      .catch((err) => (emails.length && err?.status === 400 ? q([]) : Promise.reject(err)))
      .then((f) => {
        people = (f.people ?? []).map((p) => ({ email: p.email, busy: p.busy ?? [] }));
        loadError = false;
      }, () => {
        if (!ctrl.signal.aborted) loadError = true;
      });
    return () => ctrl.abort();
  });

  const days = $derived(phone ? [startOfDay(shown)] : daysOf("week", week));
  const strip = $derived(daysOf("week", week, true));
  const looks: Look[] = ["c0", "c1", "c2", "c3", "c4"];
  const nameOf = (email: string) => to.find((a) => a.email.toLowerCase() === email.toLowerCase())?.name || email;
  const optionNo = (d: Date) => picks.findIndex((p) => p.getTime() === d.getTime()) + 1;

  const cols = $derived.by((): Col[] =>
    days.map((day) => {
      const mine: Block[] = [];
      const bars: Block[][] = people.slice(1).map(() => []);
      people.forEach((p, i) => {
        for (const [j, b] of p.busy.entries()) {
          const w = within(new Date(b.start), new Date(b.end), day);
          if (!w) continue;
          const t = b.title || "Busy";
          const span = timeSpan(new Date(b.start), new Date(b.end));
          if (i === 0) mine.push({ key: `me-${j}`, title: t, time: span, s: w.s, e: w.e, look: "own", lock: !b.title, label: `You: ${t}, ${span}` });
          else bars[i - 1].push({ key: `${p.email}-${j}`, title: `${nameOf(p.email)}: ${t}`, time: span, s: w.s, e: w.e, look: looks[(i - 1) % 5], label: `${nameOf(p.email)}: busy, ${span}` });
        }
      });
      const opts: Block[] = picks.filter((d) => sameDay(d, day)).map((d) => {
        const end = new Date(d.getTime() + minutes * 60_000);
        const w = within(d, end, day) ?? { s: 0, e: 0 };
        return { key: `opt-${d.getTime()}`, title: `Option ${optionNo(d)}`, time: timeSpan(d, end), s: w.s, e: w.e, look: "pick" as Look,
          label: `Option ${optionNo(d)}, ${timeSpan(d, end)}. Take it out`, onselect: () => (picks = picks.filter((p) => p.getTime() !== d.getTime())) };
      });
      const drawing: Block[] = draft && sameDay(draft.day, day)
        ? [{ key: "draft", title: "New option", time: "", s: draft.s, e: draft.e, look: "pick", label: "The time being drawn" }] : [];
      return {
        key: day.toISOString(), label: day.toLocaleDateString("en-GB", { weekday: "long", day: "numeric", month: "long" }),
        head: { kind: "day", dow: day.toLocaleDateString("en-GB", { weekday: "short" }), num: String(day.getDate()), today: sameDay(day, now) },
        allday: [], today: sameDay(day, now), now: sameDay(day, now) ? now.getHours() + now.getMinutes() / 60 : null,
        lanes: [{ key: "main", blocks: [...mine, ...opts, ...drawing] }, ...bars.map((blocks, i) => ({ key: `bar${i}`, bar: true, blocks }))],
      };
    }),
  );
  const span = $derived(gridHours(cols.flatMap((c) => c.lanes.flatMap((l) => l.blocks))));

  function draw(col: Col, s: number, e: number, done: boolean) {
    const day = new Date(col.key);
    draft = done ? null : { day, s, e };
    if (!done) return;
    const at = (h: number) => new Date(day.getFullYear(), day.getMonth(), day.getDate(), Math.floor(h), Math.round((h % 1) * 60));
    const fresh = slotsOf(at(s), at(e), minutes).filter((d) => d > new Date());
    if (!fresh.length) return void (problem = "That time has passed. Draw a time later on.");
    problem = picks.length + fresh.length > 12 ? "An offer holds at most 12 times." : "";
    picks = merged([...picks, ...fresh]);
  }

  const dayCount = $derived(new Set(picks.map((d) => startOfDay(d).getTime())).size);
  const summary = $derived(
    picks.length ? `${picks.length} option${picks.length > 1 ? "s" : ""} on ${dayCount} day${dayCount > 1 ? "s" : ""}` : "No options yet",
  );

  async function insert() {
    if (!picks.length || sending) return;
    [sending, problem] = [true, ""];
    try {
      const made = await api.offerTimes({
        minutes, starts: picks.map((d) => d.toISOString()), timeZone: zone(), subject: subject.trim() || undefined,
        guest: guest ? { name: guest.name || undefined, email: guest.email } : undefined,
      });
      oninsert(made);
    } catch (err) {
      const e = err as { status?: number; message?: string };
      problem = e.status === 403 ? "Sign in again to offer times." : e.status === 422 || e.status === 400 ? (e.message ?? "Check the times.") : "Fluyo could not make the offer. Try again in a moment.";
    } finally {
      sending = false;
    }
  }
</script>

<section class="panel card" class:phone aria-labelledby="offer-h" data-testid="offer-panel">
  <div class="head">
    {#if phone}<button type="button" class="round press focus" aria-label="Back to the message" onclick={onclose}><Icon name="back" class="icon-m" /></button>{/if}
    <h2 id="offer-h" class="t-display-s grow">Offer times</h2>
    {#if !phone}
      <span class="muted t-small">Week {weekNumber(week)}</span>
      <button type="button" class="round press focus" aria-label="Previous week" onclick={() => (shown = addDays(week, -7))}><Icon name="prev" class="icon-m" /></button>
      <button type="button" class="round press focus" aria-label="Next week" onclick={() => (shown = addDays(week, 7))}><Icon name="next" class="icon-m" /></button>
      <button type="button" class="round ghost press focus" aria-label="Close Offer times" onclick={onclose}><Icon name="close" class="icon-m" /></button>
    {/if}
  </div>
  {#if phone && guest}<span class="muted t-small">For {guest.name || guest.email}{subject.trim() ? ` · ${subject.trim()}` : ""}</span>{/if}
  <div class="bar">
    {#if !phone}<span class="muted t-small">Each time</span>{/if}
    <div role="group" aria-label="Meeting length" class="segments" class:wide={phone}>
      {#each offerLengths as m (m)}
        <button type="button" aria-pressed={m === minutes} class="segment press focus" class:on={m === minutes} onclick={() => (minutes = m)}>{lengthLabel(m)}</button>
      {/each}
    </div>
    {#if !phone}<span class="where t-small"><Icon name="wave" />Your time, {city(zone())}.</span>{/if}
  </div>
  {#if phone}
    <nav aria-label={`Week ${weekNumber(week)}`} class="strip">
      {#each strip as d (d.getTime())}
        {@const n = picks.filter((p) => sameDay(p, d)).length}
        <button type="button" aria-current={sameDay(d, shown) ? "date" : undefined} class="strip-day press focus" class:on={sameDay(d, shown)} onclick={() => (shown = d)}>
          <span class="t-caption">{d.toLocaleDateString("en-GB", { weekday: "narrow" })}</span><span class="strip-num">{d.getDate()}</span><span class="t-caption strong">{n || ""}</span>
        </button>
      {/each}
    </nav>
    <span class="t-small where">{shown.toLocaleDateString("en-GB", { weekday: "long", day: "numeric" })} · your time, {city(zone())}</span>
  {/if}
  {#if loadError}<p class="muted t-small">Your busy time did not load; you can still draw times.</p>{/if}
  <TimeGrid {cols} from={span.from} to={span.to} label={phone ? shown.toDateString() : `Week ${weekNumber(week)}, your calendar`} ondraw={draw} />
  <p class="muted t-small hint">
    {phone ? "Touch and hold a free stretch, then drag to draw. Tap an option to take it out." : `Drag in a free stretch to draw a time. A block longer than ${lengthLabel(minutes)} splits into ${lengthLabel(minutes)} options. Click an option to take it out.`}
  </p>
  {#if problem}<p class="problem t-small" role="alert">{problem}</p>{/if}
  <div class="foot">
    <span class="sum"><span class="strong" data-testid="offer-summary">{summary}</span><span class="muted t-small">{phone ? `Nothing held until ${guestFirst} picks` : `Nothing is held in your calendar until ${guestFirst} picks one.`}</span></span>
    <button type="button" class="btn btn-primary btn-l press focus" disabled={!picks.length || sending} onclick={insert} aria-keyshortcuts="Control+Enter Meta+Enter">
      {sending ? "Inserting" : phone ? "Insert" : `Insert ${picks.length || ""} time${picks.length === 1 ? "" : "s"}`.replace("  ", " ")}
    </button>
  </div>
</section>

<style>
  /* Open, the panel stands beside the message, which keeps its width: these rules load with it. */
  :global(.column.drawing) { max-width: calc(var(--thread-max) + var(--page-basis)); }
  :global(.beside:has(> .panel)) { display: flex; flex-wrap: wrap; gap: var(--space-6); align-items: flex-start; }
  :global(.beside:has(> .panel) > .composer) { flex: 1 1 var(--pile-min); min-width: 0; max-width: var(--thread-max); }
  /* On a phone the panel takes the screen; its back button returns to the message. */
  :global(.column.drawing:has(.panel.phone) > .back), :global(.column.drawing:has(.panel.phone) > .head), :global(.column.drawing:has(.panel.phone) .composer) { display: none; }
  .panel { flex: 2 1 var(--page-basis); min-width: 0; display: flex; flex-direction: column; gap: var(--space-4); padding: var(--space-6); box-shadow: var(--shadow-raised); }
  .head { display: flex; align-items: center; gap: var(--space-3); }
  .grow { flex: 1; margin: 0; }
  .round { width: var(--control-m); height: var(--control-m); display: flex; align-items: center; justify-content: center; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); background: transparent; color: var(--ink); cursor: pointer; }
  .round.ghost { border-color: transparent; color: var(--ink-2); }
  .bar { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3) var(--space-4); }
  .segments { display: inline-flex; padding: calc(var(--hairline) * 3); border-radius: var(--radius-pill); background: var(--surface-chip); }
  .segments.wide { display: flex; flex: 1 1 100%; }
  .segments.wide .segment { flex: 1 1 0; }
  .segment { min-height: var(--control-s); padding: 0 var(--space-3); white-space: nowrap; border: 0; border-radius: var(--radius-pill); background: transparent; color: var(--ink); font: inherit; font-size: var(--small-size); font-weight: var(--ui-weight); cursor: pointer; }
  .segment.on { background: var(--surface); box-shadow: var(--shadow-raised); font-weight: var(--body-strong-weight); }
  .where { display: inline-flex; align-items: center; gap: var(--space-2); color: var(--ink-2); }
  .strip { display: flex; gap: calc(var(--hairline) * 2); }
  .strip-day { flex: 1 1 0; display: flex; flex-direction: column; align-items: center; gap: var(--space-1); min-height: var(--space-16); padding-top: var(--space-2); border: 0; border-radius: var(--radius-row); background: transparent; color: var(--ink); font: inherit; cursor: pointer; }
  .strip-day.on { background: var(--accent); color: var(--on-accent); }
  .strip-num { font-family: var(--font-display); font-size: var(--ui-size); font-weight: var(--body-strong-weight); }
  .strong { font-weight: var(--body-strong-weight); }
  .hint, .problem { margin: 0; }
  .problem { color: var(--status-error-fg); }
  .foot { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); padding-top: var(--space-4); border-top: var(--hairline) solid var(--divider); }
  .sum { flex: 1 1 var(--hint-text-basis); display: flex; flex-direction: column; }
</style>
