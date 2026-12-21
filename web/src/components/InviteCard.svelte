<script lang="ts" module>
  import type { Attachment } from "../lib/api";

  /** An invitation travels as a text/calendar part (or an .ics file) in the mail. */
  export const isInvite = (a: Attachment) => a.type.toLowerCase().startsWith("text/calendar") || /\.ics$/i.test(a.name);
</script>

<script lang="ts">
  import { api, type Answer, type CalEvent } from "../lib/api";
  import { answerText, clashes, clock, dateValue, dayTitle, me, parseInvite, sameDay, timeSpan, type Invite } from "../lib/calendar";
  import { andList } from "../lib/format";
  import { announce, go, handle, session } from "../lib/state.svelte";
  import Icon from "./Icon.svelte";

  // The invitation card of row 21, above the text of an invitation mail: the event, who else is
  // invited, a clash with your calendar, and Going, Maybe or No. The answer goes to the organiser by mail.
  let { file, from }: { file: Attachment; from: string } = $props();

  let invite = $state<Invite | null>(null);
  let event = $state<CalEvent | null>(null);
  let clash = $state<CalEvent[]>([]);
  let busy = $state(false);

  $effect(() => {
    const f = file;
    let alive = true;
    (async () => {
      const inv = parseInvite(await api.fileText(f));
      if (!alive || !inv.start || !inv.end || (inv.method && inv.method !== "REQUEST")) return;
      invite = inv;
      const pad = 3_600_000;
      const [cals, all] = await Promise.all([api.calendars(), api.events(new Date(inv.start.getTime() - pad), new Date(inv.end.getTime() + pad))]);
      if (!alive) return;
      // Only your own calendars count: a colleague's calendar beside yours holds their copy of the same event.
      const mineIds = new Set(cals.filter((c) => c.mine).map((c) => c.id));
      const around = all.filter((e) => (e.calendarIds ?? []).some((id) => mineIds.has(id)));
      const same = (e: CalEvent) => new Date(e.start).getTime() === inv.start?.getTime();
      event = around.find((e) => same(e) && e.title === inv.title) ?? around.find(same) ?? null;
      clash = clashes(around, inv.start, inv.end, event?.id ?? "", session.user);
    })().catch(handle);
    return () => (alive = false);
  });

  const mine = $derived(event ? me(event, session.user) : undefined);
  const others = $derived((event?.attendees ?? []).filter((a) => a.email.toLowerCase() !== session.user.toLowerCase()));
  const first = (n: string) => n.split(/[\s@]/)[0];
  const invitedLine = $derived.by(() => {
    if (!event?.attendees?.length) return "";
    const by = (st: string[]) => others.filter((a) => st.includes(a.status)).map((a) => first(a.name || a.email));
    const parts = [[by(["accepted"]), "going"], [by(["tentative"]), "maybe"], [by(["declined"]), "not going"], [by(["needs-action"]), "not answered"]] as const;
    const said = parts.filter(([n]) => n.length).map(([n, w]) => `${andList([...n])} ${w}`).join(", ");
    return `${event.attendees.length} invited${said ? `: ${said}` : ""}`;
  });

  // The little timeline of the clash: an hour before and after, both events on it.
  const range = $derived.by(() => {
    if (!invite?.start || !invite.end) return { from: 0, to: 1 };
    const hs = [invite.start, invite.end, ...clash.flatMap((c) => [new Date(c.start), new Date(c.end)])].filter((d) => sameDay(d, invite?.start ?? d)).map((d) => d.getHours() + d.getMinutes() / 60);
    return { from: Math.max(0, Math.floor(Math.min(...hs)) - 1), to: Math.min(24, Math.ceil(Math.max(...hs)) + 1) };
  });
  const x = (d: Date) => `${((d.getHours() + d.getMinutes() / 60 - range.from) / (range.to - range.from)) * 100}%`;
  const w = (a: Date, b: Date) => `${((b.getTime() - a.getTime()) / 3_600_000 / (range.to - range.from)) * 100}%`;
  const ticks = $derived(Array.from({ length: range.to - range.from + 1 }, (_, i) => range.from + i));

  async function answer(status: Answer) {
    if (!event) return;
    busy = true;
    try {
      event = await api.respond(event.id, status);
      announce(`${answerText(status)}: your answer goes to ${from} by mail.`);
    } catch (err) {
      handle(err);
      announce("Your answer was not sent. Try again in a moment.");
    } finally {
      busy = false;
    }
  }
  const dayHref = $derived(invite?.start ? `/calendar?${new URLSearchParams({ view: "day", date: dateValue(invite.start), ...(event ? { event: event.id } : {}) })}` : "/calendar");
</script>

{#if invite?.start && invite.end}
  {@const s = invite.start}
  {@const e = invite.end}
  <section aria-labelledby="inv-h" class="card invite" data-testid="invite-card">
    <div class="top">
      <div class="tile" aria-hidden="true">
        <span class="dow t-caption">{s.toLocaleDateString("en-GB", { weekday: "short" })}</span>
        <span class="num">{s.getDate()}</span>
        <span class="mon t-caption muted">{s.toLocaleDateString("en-GB", { month: "short" })}</span>
      </div>
      <div class="facts">
        <span class="t-small muted">Invitation from {from}</span>
        <h2 id="inv-h" class="t-display-s">{invite.title || "(no title)"}</h2>
        <span class="ink-2">{dayTitle(s)}, <span class="nowrap">{timeSpan(s, e)}</span></span>
        {#if invite.location}<span class="ink-2">{invite.location}</span>{/if}
        {#if invitedLine}<span class="t-small muted">{invitedLine}</span>{/if}
      </div>
    </div>
    {#if clash.length}
      <div role="note" aria-labelledby="clash-h" class="clash">
        <span id="clash-h" class="strong"><Icon name="alert" />Clashes with {andList(clash.map((c) => `${c.title || "Busy"}, ${clock(new Date(c.start))}–${clock(new Date(c.end))}`))}</span>
        <div class="line" aria-hidden="true">
          <span class="ticks t-caption">{#each ticks as h (h)}<span>{String(h).padStart(2, "0")}:00</span>{/each}</span>
          <span class="bar this" style:left={x(s)} style:width={w(s, e)}>{invite.title}</span>
          {#each clash as c (c.id)}<span class="bar other" style:left={x(new Date(c.start))} style:width={w(new Date(c.start), new Date(c.end))}>{c.title || "Busy"}</span>{/each}
        </div>
      </div>
    {/if}
    <div class="answer">
      <span class="t-small label">Your answer</span>
      {#if event && mine}
        <div role="group" aria-label="Your answer" class="answers">
          {#each [["accepted", "Going"], ["tentative", "Maybe"], ["declined", "No"]] as [st, t] (st)}
            <button type="button" class="btn btn-l press focus grow" class:on={mine.status === st} aria-pressed={mine.status === st} disabled={busy} onclick={() => answer(st as Answer)}>
              {#if mine.status === st}<Icon name="check" />{/if}{t}
            </button>
          {/each}
        </div>
      {:else}
        <p class="t-small muted">This invitation is not in your calendar, so it takes no answer here.</p>
      {/if}
      <div class="links t-small"><a href={dayHref} onclick={(ev) => { ev.preventDefault(); go(dayHref); }}>Open {s.toLocaleDateString("en-GB", { weekday: "long" })}</a></div>
    </div>
    <p class="t-small muted">The invitation is in your calendar as not answered until you choose. Your answer goes to {from} by mail.</p>
  </section>
{/if}

<style>
  .invite { display: flex; flex-direction: column; gap: var(--space-5); padding: var(--space-6) var(--space-7); margin: var(--space-2) 0 var(--space-4); }
  .top { display: flex; gap: var(--space-4); align-items: flex-start; }
  .tile { flex: none; width: var(--space-16); display: flex; flex-direction: column; align-items: center; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-row); overflow: hidden; }
  .dow { width: 100%; text-align: center; background: var(--accent); color: var(--on-accent); font-weight: var(--body-strong-weight); }
  .num { font-family: var(--font-display); font-size: var(--display-m-size); font-weight: var(--body-strong-weight); line-height: var(--display-m-line); }
  .mon { padding-bottom: var(--space-1); }
  .facts { display: flex; flex-direction: column; gap: var(--hairline); min-width: 0; }
  .ink-2 { color: var(--ink-2); }
  .nowrap { white-space: nowrap; }
  .clash { display: flex; flex-direction: column; gap: var(--space-3); padding: var(--space-3) var(--space-4); border-radius: var(--radius-row); background: var(--status-remind-bg); color: var(--status-remind-fg); }
  .strong { display: flex; align-items: center; gap: var(--space-2); font-weight: var(--body-strong-weight); font-size: var(--small-size); }
  .line { position: relative; height: var(--space-16); border-radius: var(--radius-input); background: var(--surface); color: var(--ink); }
  .ticks { position: absolute; left: 0; top: var(--space-1); width: 100%; display: flex; justify-content: space-between; padding: 0 var(--space-2); color: var(--muted); font-variant-numeric: tabular-nums; }
  .bar {
    position: absolute; height: var(--space-5); padding: 0 var(--space-2); border-radius: var(--space-2); overflow: hidden; white-space: nowrap;
    font-size: var(--caption-size); font-weight: var(--body-strong-weight); line-height: var(--space-5);
  }
  .this { top: var(--space-5); border: var(--hairline) dashed var(--accent); color: var(--accent); }
  .other { top: calc(var(--space-10) + var(--hairline)); background: var(--accent-tint); color: var(--accent-ink); }
  .answer { display: flex; flex-direction: column; gap: var(--space-2); }
  .label { color: var(--label); font-weight: var(--body-strong-weight); }
  .answers { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .grow { flex: 1 1 0; }
  .btn.on { background: var(--accent-tint); border-color: var(--accent); color: var(--accent-ink); }
  .links { display: flex; flex-wrap: wrap; gap: var(--space-2) var(--space-4); }
</style>
