<script lang="ts">
  import { untrack } from "svelte";
  import Avatar from "../components/Avatar.svelte";
  import ConfirmDialog from "../components/ConfirmDialog.svelte";
  import Icon from "../components/Icon.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { api, ApiError, type Booking, type BookingPage, type Made, type Weekday } from "../lib/api";
  import { aheadLabel, choices, clock, dayOf, lengthLabel, noticeLabel, weekdays } from "../lib/booking";
  import { announce, nav } from "../lib/state.svelte";

  // Settings › Booking link, Calendar canvas row 5: the hours, lengths and room around a booking that the
  // booking page offers, its link, and what was booked through it. Every change saves at once.
  let page = $state<BookingPage | null>(null);
  let b = $state<Booking | null>(null);
  let made = $state<Made[]>([]);
  let error = $state<ApiError | null>(null);
  let saveError = $state("");
  let editing = $state<Weekday | "">("");
  let copied = $state(false);
  let asking = $state(false), renewing = $state(false);

  // A new link for a link that draws abuse: the old one answers 404, also in mail already sent.
  async function renew() {
    renewing = true;
    saveError = "";
    try {
      page = await api.newBookingLink();
      copied = false;
      announce("Your booking page has a new link. The old one no longer works.");
    } catch (err) {
      saveError = (err as ApiError).message;
    } finally {
      renewing = false;
      asking = false;
    }
  }

  function load() {
    error = null;
    api.booking().then((p) => { page = p; b = strip(p); }, (e) => (error = e));
    api.bookings().then((l) => (made = l), () => {});
  }
  $effect(() => untrack(load));

  // The settings to send back: the page's answer without what the server adds.
  const strip = (p: BookingPage): Booking => {
    const { on, title, lengths, hours, timeZone, bufferBefore, bufferAfter, noticeMinutes, aheadDays, maxPerDay } = p;
    return structuredClone({ on, title, lengths, hours, timeZone, bufferBefore, bufferAfter, noticeMinutes, aheadDays, maxPerDay });
  };

  // Whether the person picked the window or the notice themselves; an untouched one sends back their own.
  let touched = { ahead: false, notice: false };

  let saving: Promise<void> = Promise.resolve();
  function save(say = "Saved.") {
    if (!b) return;
    const next = $state.snapshot(b) as Booking;
    // A window or notice the person did not pick sends back their own, which the policy may have cut,
    // so a looser policy later gives it back.
    if (page?.own) {
      if (!touched.ahead) next.aheadDays = page.own.aheadDays;
      if (!touched.notice) next.noticeMinutes = page.own.noticeMinutes;
    }
    saving = saving.then(async () => {
      saveError = "";
      try {
        page = await api.setBooking(next);
        announce(say);
      } catch (err) {
        saveError = (err as ApiError).message;
        if (page) b = strip(page);
        touched = { ahead: false, notice: false };
      }
    });
  }

  function toggleOn() {
    if (!b) return;
    b.on = !b.on;
    save(b.on ? "Your booking page is on." : "Your booking page is off. Its line under your signature is gone.");
  }
  function toggleLength(m: number) {
    if (!b) return;
    const has = b.lengths.includes(m);
    if (has && b.lengths.length === 1) return announce("Keep at least one length.");
    b.lengths = has ? b.lengths.filter((x) => x !== m) : [...b.lengths, m].sort((x, y) => x - y);
    save();
  }
  function toggleDay(d: Weekday) {
    if (!b) return;
    b.hours[d] = b.hours[d].length ? [] : [{ start: "09:00", end: "17:00" }];
    if (!b.hours[d].length && editing === d) editing = "";
    save();
  }
  function addSpan(d: Weekday) {
    if (!b) return;
    const last = b.hours[d].at(-1);
    b.hours[d] = [...b.hours[d], { start: last?.end ?? "09:00", end: "17:00" }];
  }
  function removeSpan(d: Weekday, i: number) {
    if (!b) return;
    b.hours[d] = b.hours[d].filter((_, j) => j !== i);
    save();
  }
  const spans = (d: Weekday) => b?.hours[d].map((w) => `${w.start}–${w.end}`).join(", ") ?? "";

  async function copy() {
    if (!page?.link) return;
    try {
      await navigator.clipboard.writeText(page.link);
      copied = true;
      announce("Your booking link is copied.");
    } catch {
      announce("Your browser did not allow copying. Select the link and copy it.");
    }
  }

  const when = (m: Made) => {
    const tz = b?.timeZone ?? "Europe/Amsterdam";
    const d = new Date(`${dayOf(m.start, tz)}T12:00:00Z`);
    return `${new Intl.DateTimeFormat("en-GB", { weekday: "short", day: "numeric", month: "short", timeZone: "UTC" }).format(d)}, ${clock(m.start, tz)}`;
  };
  // The organisation's policy bounds the choices: no window past its longest, no notice under its shortest.
  const minNotice = $derived(page?.policy?.minNoticeMinutes ?? 0);
  const maxAhead = $derived(page?.policy?.maxAheadDays ?? 56);
  const minutesOf = (m: Made) => Math.round((new Date(m.end).getTime() - new Date(m.start).getTime()) / 60_000);
</script>

{#snippet unloaded()}
  <States title="This part did not load" text="Fluyo may have been updated since this tab opened, or the connection dropped. Try again to load the current version."
    art="unplugged" error={new ApiError(0, "This part did not load.", "")} onretry={() => location.reload()} />
{/snippet}

{#if asking}
  <ConfirmDialog title="Get a new link?" text="The old link stops working, also in mail you already sent. Your signature carries the new one from now on. Bookings made stay."
    confirm="Get a new link" icon="restore" busy={renewing} onconfirm={renew} oncancel={() => (asking = false)} />
{/if}

<div class="column wide">
  <nav aria-label="Breadcrumb" class="t-small muted"><a href="/settings/signature" onclick={(e) => nav(e, "/settings/signature")} class="focus">Settings</a> · Booking link</nav>
  {#if error && !b}
    <States title="Your booking link did not load" text="Fluyo could not reach the server. Try again in a moment." {error} onretry={load} action="Back to Inbox" href="/" />
  {:else if !b || !page}
    <Skeleton label="Loading your booking link" />
  {:else}
    <header class="head">
      <div class="title">
        <h1 class="t-display-xl page-title">Booking link</h1>
        <p class="muted">People outside your organisation pick a time from your free hours. Fluyo checks your calendar first, so a time you fill is gone from the page.</p>
      </div>
      <span class="on t-small">{b.on ? "On" : "Off"}
        <button type="button" role="switch" aria-checked={b.on} aria-label="Booking link on" class="switch press focus" class:checked={b.on} onclick={toggleOn}><span class="knob"></span></button>
      </span>
    </header>
    {#if saveError}<p class="error t-small" role="alert">Not saved. {saveError}</p>{/if}
    {#if page.policy && !page.policy.allowed}<p class="muted t-small" data-testid="booking-not-allowed">Your organisation does not allow booking links now, so the page stays off. An admin can allow them on the Admin page.</p>
    {:else if b.on && !page.ready}<p class="muted t-small" data-testid="booking-not-ready">Save once in the web app to finish turning your page on.</p>{/if}

    <div class="cards">
      <div class="stack">
        <section aria-labelledby="bl-link" class="card box">
          <h2 id="bl-link" class="t-ui strong">What people book</h2>
          <div class="field">
            <label for="bl-url" class="t-small label">Your link</label>
            {#if page.link}
              <div class="row"><input id="bl-url" readonly value={page.link} class="input mono focus grow" data-testid="booking-link" /><button type="button" class="btn btn-l press focus" onclick={copy}><Icon name={copied ? "check" : "copy"} />{copied ? "Copied" : "Copy"}</button></div>
              <span class="muted t-small">Under your signature as {"{booking}"} when the signature for everyone holds it.
                <button type="button" class="link t-small focus" onclick={() => (asking = true)}>Get a new link</button></span>
            {:else}
              <span class="muted t-small" id="bl-url">Turn the page on to get your link. It stays the same after that.</span>
            {/if}
          </div>
          <div class="field">
            <label for="bl-title" class="t-small label">Name on the page</label>
            <input id="bl-title" maxlength="200" bind:value={b.title} placeholder={`Book a time with ${page.name}`} class="input focus" onchange={() => save()} />
          </div>
          <div class="field">
            <span class="t-small label">Lengths a visitor can pick</span>
            <div class="chips">
              {#each choices([15, 30, 45, 60], 0).filter((m) => m) as m (m)}
                <button type="button" aria-pressed={b.lengths.includes(m)} class="chip press focus" class:picked={b.lengths.includes(m)} onclick={() => toggleLength(m)}>
                  {#if b.lengths.includes(m)}<Icon name="check" />{/if}{lengthLabel(m)}
                </button>
              {/each}
            </div>
          </div>
        </section>

        <section aria-labelledby="bl-hours" class="card box tight">
          <div><h2 id="bl-hours" class="t-ui strong">Your booking hours</h2><p class="muted t-small">Within these hours, only the times your calendar shows free. Times in {b.timeZone.split("/").pop()?.replace(/_/g, " ")} time.</p></div>
          {#each weekdays as w (w.key)}
            {@const on = b.hours[w.key].length > 0}
            <div class="day">
              <div class="day-row">
                <span class="day-name">{w.name}</span>
                <span class="spans" class:muted={!on}>{on ? spans(w.key) : "Not bookable"}</span>
                {#if on}<button type="button" class="link t-small focus" aria-expanded={editing === w.key} onclick={() => (editing = editing === w.key ? "" : w.key)}>{editing === w.key ? "Done" : "Change"}</button>{/if}
                <button type="button" role="switch" aria-checked={on} aria-label={`Bookable on ${w.name}`} class="switch press focus" class:checked={on} onclick={() => toggleDay(w.key)}><span class="knob"></span></button>
              </div>
              {#if editing === w.key}
                <div class="edit">
                  {#each b.hours[w.key] as span, i (i)}
                    <div class="span-row">
                      <label class="t-small">From<input type="time" step="300" bind:value={span.start} class="input focus" onchange={() => save()} /></label>
                      <label class="t-small">Until<input type="time" step="300" bind:value={span.end} class="input focus" onchange={() => save()} /></label>
                      {#if b.hours[w.key].length > 1}<button type="button" class="btn btn-ghost btn-s press focus" aria-label={`Remove ${span.start}–${span.end}`} onclick={() => removeSpan(w.key, i)}><Icon name="close" /></button>{/if}
                    </div>
                  {/each}
                  {#if b.hours[w.key].length < 4}<button type="button" class="btn btn-ghost btn-s press focus add" onclick={() => addSpan(w.key)}>Add hours</button>{/if}
                </div>
              {/if}
            </div>
          {/each}
        </section>
      </div>

      <div class="stack">
        <section aria-labelledby="bl-room" class="card box">
          <h2 id="bl-room" class="t-ui strong">Room around a booking</h2>
          <div class="pairs">
            <label class="field t-small label">Free time before
              <select bind:value={b.bufferBefore} class="input focus" onchange={() => save()}>{#each choices([0, 5, 10, 15, 30], b.bufferBefore) as m (m)}<option value={m}>{m ? `${m} min` : "None"}</option>{/each}</select></label>
            <label class="field t-small label">Free time after
              <select bind:value={b.bufferAfter} class="input focus" onchange={() => save()}>{#each choices([0, 5, 10, 15, 30], b.bufferAfter) as m (m)}<option value={m}>{m ? `${m} min` : "None"}</option>{/each}</select></label>
            <label class="field t-small label">Shortest notice
              <select bind:value={b.noticeMinutes} class="input focus" onchange={() => { touched.notice = true; save(); }}>{#each choices([240, 1440, 2880], b.noticeMinutes).filter((m) => m >= minNotice) as m (m)}<option value={m}>{noticeLabel(m)}</option>{/each}</select></label>
            <label class="field t-small label">How far ahead
              <select bind:value={b.aheadDays} class="input focus" onchange={() => { touched.ahead = true; save(); }}>{#each choices([7, 14, 28, 56], b.aheadDays).filter((d) => d <= maxAhead) as d (d)}<option value={d}>{aheadLabel(d)}</option>{/each}</select></label>
            <label class="field t-small label">Most bookings a day
              <select bind:value={b.maxPerDay} class="input focus" onchange={() => save()}>{#each [...choices([1, 2, 3, 5], b.maxPerDay).filter((n) => n), 0] as n (n)}<option value={n}>{n || "No limit"}</option>{/each}</select></label>
          </div>
        </section>

        <section aria-labelledby="bl-prev" class="card box">
          <div class="prev-head"><h2 id="bl-prev" class="t-ui strong">Booked through your link</h2>
            {#if page.link && b.on}<a href={page.link} target="_blank" rel="noopener" class="t-small focus">See your page as a visitor</a>{/if}</div>
          {#if made.length}
            <ul class="made">
              {#each made as m (m.event + m.start)}
                <li class="made-row">
                  {#if m.via}<span class="bot" aria-hidden="true"><Icon name="newsenders" /></span>{:else}<Avatar person={m.name} size="m" />{/if}
                  <span class="made-who"><span class="t-small strong">{m.via || m.name}</span><span class="t-small muted">{m.via ? `Booked for ${m.name}` : `${b.title || "Meeting"}, ${lengthLabel(minutesOf(m))}`}</span></span>
                  <span class="t-small when">{when(m)}</span>
                </li>
              {/each}
            </ul>
          {:else}
            <p class="muted t-small">Nothing booked yet. Bookings show here, with who made them.</p>
          {/if}
        </section>
      </div>
    </div>
    <!-- The page's look loads as a chunk of its own. -->
    {#await import("../components/PageStyleEditor.svelte") then m}<m.default mode="own" name={page.name} title={b.title} />{:catch}{@render unloaded()}{/await}
  {/if}
</div>

<style>
  .wide { max-width: var(--decide-max); }
  .head { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: var(--space-4) var(--space-6); }
  .title { display: flex; flex-direction: column; gap: var(--space-1); flex: 1 1 var(--header-text-basis); min-width: 0; }
  .title p { margin: 0; }
  .on { display: inline-flex; align-items: center; gap: var(--space-3); font-weight: var(--ui-weight); }
  .switch { flex: none; width: var(--tab-pill-w); height: var(--tab-pill-h); padding: calc(var(--hairline) * 3); box-sizing: border-box; display: flex; justify-content: flex-start; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); background: var(--surface-chip); cursor: pointer; }
  .switch.checked { justify-content: flex-end; border-color: var(--accent); background: var(--accent); }
  .knob { width: var(--space-5); height: var(--space-5); border-radius: 50%; background: var(--surface); box-shadow: var(--shadow-raised); }
  .checked .knob { background: var(--on-accent); }
  .cards { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(var(--header-text-basis), 100%), 1fr)); gap: var(--space-4); align-items: start; }
  .stack { display: flex; flex-direction: column; gap: var(--space-4); }
  .box { padding: var(--space-6) var(--space-7); display: flex; flex-direction: column; gap: var(--space-4); }
  .tight { gap: var(--space-2); }
  .strong { margin: 0; font-weight: var(--ui-weight); }
  .field { display: flex; flex-direction: column; gap: var(--space-1); min-width: 0; }
  .label { font-weight: var(--ui-weight); color: var(--label); }
  .row { display: flex; gap: var(--space-2); }
  .grow { flex: 1; min-width: 0; }
  .input { min-height: var(--control-l); padding: 0 var(--space-3); box-sizing: border-box; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); background: var(--surface); font: inherit; font-size: var(--body-size); font-weight: normal; color: var(--ink); width: 100%; }
  .chips { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .chip { white-space: nowrap; display: inline-flex; align-items: center; gap: var(--space-1); min-height: var(--control-m); padding: 0 var(--space-4); border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); background: transparent; color: var(--ink-2); font: inherit; font-size: var(--small-size); font-weight: var(--ui-weight); cursor: pointer; }
  .chip.picked { border-color: var(--accent); background: var(--accent-tint); color: var(--accent-ink); }
  .day { border-bottom: var(--hairline) solid var(--divider); }
  .day:last-child { border-bottom: 0; }
  .day-row { display: flex; align-items: center; gap: var(--space-3); min-height: calc(var(--control-l) + var(--space-2)); }
  .day-name { width: calc(var(--space-16) * 1.5); font-weight: var(--ui-weight); }
  .spans { flex: 1; font-variant-numeric: tabular-nums; }
  .link { padding: 0; border: 0; background: transparent; color: var(--accent); font: inherit; cursor: pointer; }
  .edit { display: flex; flex-direction: column; gap: var(--space-2); padding: 0 0 var(--space-4); }
  .span-row { display: flex; align-items: flex-end; gap: var(--space-3); }
  .span-row label { display: flex; flex-direction: column; gap: var(--space-1); color: var(--label); font-weight: var(--ui-weight); flex: 1; }
  .add { align-self: flex-start; }
  .pairs { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--space-4); }
  .prev-head { display: flex; align-items: baseline; justify-content: space-between; gap: var(--space-3); }
  .made { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; }
  .made-row { display: flex; align-items: center; gap: var(--space-3); min-height: var(--space-14); border-bottom: var(--hairline) solid var(--divider); }
  .made-row:last-child { border-bottom: 0; }
  .made-who { display: flex; flex-direction: column; flex: 1; min-width: 0; }
  .bot { width: var(--avatar-m); height: var(--avatar-m); flex: none; border-radius: 50%; display: flex; align-items: center; justify-content: center; background: var(--surface-chip); color: var(--ink-2); }
  .when { color: var(--ink-2); white-space: nowrap; }
  .error { margin: 0; color: var(--status-error-fg); }
  a { color: var(--accent); }
  p { margin: 0; }
</style>
