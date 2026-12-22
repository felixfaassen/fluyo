<script lang="ts">
  import { untrack } from "svelte";
  import AppearanceMenu from "../components/AppearanceMenu.svelte";
  import Avatar from "../components/Avatar.svelte";
  import Icon from "../components/Icon.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import { MediaQuery } from "svelte/reactivity";
  import tokens from "../design/tokens.json";
  import { api, type ApiError, type Booked, type OfferPage, type Offers } from "../lib/api";
  import { byDay, city, clock, dayHeading, dayLong, dayOf, lengthLabel, monthGrid, monthName, monthSpan, weekdays, type Slot } from "../lib/booking";
  import { zone } from "../lib/calendar";
  import { compared } from "../lib/offertime";

  // A person's booking page, Calendar canvas row 5, for visitors without an account: pick a length, a day
  // and a time from the host's free times, then a name and address; the host's calendar gets the
  // event and the visitor an invitation. The page only learns free or taken.
  // With option, it shows the times offered in one mail (Calendar canvas row 7, /t/<link>/<option>) in the visitor's
  // own time, that option chosen, and the name and address filled in from the mail; booking one
  // releases the others, and an option no longer free leaves the rest of the mail's times to pick.
  // With preview, it is the page in an iframe of Settings › Booking link or the Admin page: the
  // parent posts sample times and the style sheets not yet saved (fluyo-preview), and nothing is
  // fetched or booked.
  let { link, option = 0, preview = false }: { link: string; option?: number; preview?: boolean } = $props();

  let offers = $state<Offers | null>(null);
  let error = $state<ApiError | null>(null);
  let minutes = $state(0);
  // The month shown; it starts at this month by the browser's clock, a day either side of which
  // covers the host's month whatever their zone.
  const today = new Date();
  let year = $state(today.getUTCFullYear()), month = $state(today.getUTCMonth());
  let day = $state(""), picked = $state<Slot | null>(null);
  let step = $state<"pick" | "details">("pick");
  let taken = $state(""); // the time that was booked by someone else meanwhile
  let name = $state(""), email = $state("");
  let sending = $state(false), sendError = $state("");
  let booked = $state<Booked | null>(null);

  const tz = $derived(offers?.timeZone ?? "Europe/Amsterdam");
  const days = $derived(offers ? byDay(offers.slots, tz) : new Map<string, Slot[]>());
  const host = $derived(offers?.name ?? "");
  const first = $derived(host.split(" ")[0]);

  // Loads the free times of the shown month, one month per request, so the answer always holds
  // all of it. A first visit to a month without free times moves on to the next one the page reaches.
  function load(keep = false, advance = false) {
    if (preview) return;
    error = null;
    const ym = `${year}-${String(month + 1).padStart(2, "0")}`;
    api.bookingPage(link, minutes, ...monthSpan(year, month)).then((o) => {
      offers = o;
      useSheets(o.styles);
      minutes = o.minutes;
      const ds = [...byDay(o.slots, o.timeZone).keys()].filter((d) => d.startsWith(ym));
      if (!keep || !ds.includes(day)) day = ds[0] ?? "";
      if (picked && !byDay(o.slots, o.timeZone).get(day)?.some((s) => s.start === picked?.start)) picked = null;
      if (advance && !ds.length && ym < dayOf(o.until, o.timeZone).slice(0, 7)) shift(1);
    }, (e) => (error = e));
  }
  $effect(() => untrack(() => (preview ? undefined : option ? loadOffer(true) : load(false, true))));

  // The organisation's and the person's own style sheets (docs/booking-style.md): the page's styles
  // name them, the preview posts them unsaved. They load after the page's own styles, then the pin
  // sheet, which keeps the booking controls and the privacy notice visible whatever they say.
  // They go when the page does, so they never reach the app.
  let sheets = $state<string[]>([]), unsaved = $state<string[]>([]);
  function useSheets(urls: string[] | undefined) {
    const next = urls ?? [];
    if (next.join("\n") !== sheets.join("\n")) sheets = next;
  }
  $effect(() => {
    if (!sheets.length && !unsaved.length) return;
    const els: HTMLElement[] = sheets.map((href) => Object.assign(document.createElement("link"), { rel: "stylesheet", href }));
    for (const text of unsaved) els.push(Object.assign(document.createElement("style"), { textContent: text }));
    els.push(Object.assign(document.createElement("link"), { rel: "stylesheet", href: "/book-pin.css" }));
    document.head.append(...els);
    return () => els.forEach((e) => e.remove());
  });
  $effect(() => {
    if (!preview) return;
    const on = (e: MessageEvent) => {
      if (e.origin !== location.origin || e.source !== parent || e.data?.type !== "fluyo-preview") return;
      const o = e.data.offers as Offers;
      const first = o.slots[0] ? dayOf(o.slots[0].start, o.timeZone) : "";
      if (first) [year, month] = [Number(first.slice(0, 4)), Number(first.slice(5, 7)) - 1];
      untrack(() => {
        if (!offers || !byDay(o.slots, o.timeZone).has(day)) day = first;
      });
      offers = o;
      minutes = o.minutes;
      unsaved = (e.data.css as string[]).filter((c) => c.trim());
    };
    addEventListener("message", on);
    parent.postMessage({ type: "fluyo-preview-ready" }, location.origin);
    return () => removeEventListener("message", on);
  });
  $effect(() => {
    if (offers?.title || host) document.title = `${offers?.title || `Book a time with ${host}`}`;
  });

  function length(m: number) {
    if (m === minutes) return;
    minutes = m;
    picked = null;
    load(true);
  }
  function shift(by: number) {
    const d = new Date(Date.UTC(year, month + by, 1));
    [year, month] = [d.getUTCFullYear(), d.getUTCMonth()];
    picked = null;
    load();
  }
  const thisMonth = $derived(dayOf(new Date().toISOString(), tz).slice(0, 7));
  const lastMonth = $derived(offers ? dayOf(offers.until, tz).slice(0, 7) : "");
  const shown = $derived(`${year}-${String(month + 1).padStart(2, "0")}`);

  const slots = $derived(days.get(day) ?? []);
  const morning = $derived(slots.filter((s) => !s.afternoon));
  const afternoon = $derived(slots.filter((s) => s.afternoon));
  const end = (s: Slot) => clock(new Date(new Date(s.start).getTime() + minutes * 60_000).toISOString(), tz);

  // Offer mode: the mail's times, in the visitor's own time zone.
  const mine = zone();
  const narrow = new MediaQuery(`max-width: ${tokens.layout.tokens.find((t) => t.name === "breakpoint-phone")?.value ?? "0"}`);
  let offer = $state<OfferPage | null>(null);
  let chosen = $state("");
  let gone = $state(""); // the chosen time, no longer free: shown above the rest
  const offerFirst = $derived((offer?.name ?? "").split(" ")[0]);
  const offerDays = $derived(offer ? [...byDay(offer.options, mine).entries()] : []);
  const free = (start: string) => !!offer?.options.find((o) => o.start === start)?.free;
  const label = (start: string) => `${dayHeading(dayOf(start, mine)).split(" ")[0]} ${clock(start, mine)}`;
  const otherZone = $derived(offer && compared(mine, offer.timeZone, new Date(offer.options[0]?.start ?? Date.now())));
  function loadOffer(first = false) {
    error = null;
    api.offerPage(link).then((o) => {
      offer = o;
      useSheets(o.styles);
      if (first) {
        name ||= o.guest?.name ?? "";
        email ||= o.guest?.email ?? "";
        const want = o.options[option - 1];
        if (want && !o.booked && !want.free) gone = label(want.start);
        chosen = want?.free ? want.start : "";
      } else if (chosen && !free(chosen)) chosen = "";
    }, (e) => (error = e));
  }
  async function bookOffered(e: SubmitEvent) {
    e.preventDefault();
    if (!chosen || !offer) return;
    sending = true;
    sendError = "";
    try {
      booked = await api.bookOffer(link, { start: chosen, name: name.trim(), email: email.trim() });
    } catch (err) {
      const a = err as ApiError;
      if (a.status === 409) {
        gone = label(chosen);
        chosen = "";
        loadOffer();
      } else if (a.status === 429) {
        sendError = `Too many bookings from here for now. Try again in ${Math.max(1, Math.ceil((a.retryAfter || 60) / 60))} minutes.`;
      } else if (a.status === 422 || a.status === 400) {
        sendError = "Check your name and mail address.";
      } else if (a.status === 410) {
        error = a;
      } else {
        sendError = "The booking did not go through. Try again in a moment.";
      }
    } finally {
      sending = false;
    }
  }
  const mailDay = $derived(offer ? new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "long", timeZone: mine }).format(new Date(offer.sent)) : "");
  $effect(() => {
    if (offer) document.title = offer.title;
  });

  async function book(e: SubmitEvent) {
    e.preventDefault();
    if (!picked) return;
    if (preview) {
      sendError = "This is a preview: nothing is booked.";
      return;
    }
    sending = true;
    sendError = "";
    try {
      booked = await api.book(link, { start: picked.start, minutes, name: name.trim(), email: email.trim() });
    } catch (err) {
      const a = err as ApiError;
      if (a.status === 409) {
        taken = `${dayHeading(picked.day).split(" ")[0]} ${picked.time}`;
        picked = null;
        step = "pick";
        load(true);
      } else if (a.status === 429) {
        sendError = `Too many bookings from here for now. Try again in ${Math.max(1, Math.ceil((a.retryAfter || 60) / 60))} minutes.`;
      } else if (a.status === 422 || a.status === 400) {
        sendError = "Check your name and mail address.";
      } else {
        sendError = "The booking did not go through. Try again in a moment.";
      }
    } finally {
      sending = false;
    }
  }
</script>

<div class="ground book-ground fluyo-page" class:fluyo-page-book={!option} class:fluyo-page-offer={!!option}>
  <div class="corner"><AppearanceMenu /></div>
  <div class="frame fluyo-frame">
    {#if option}
      {@render offered()}
    {:else if error}
      <section class="card box book-box gone fluyo-card fluyo-message" role="alert">
        {#if error.status === 404}
          <h1 class="t-display-m">This booking page is not available</h1>
          <p class="muted">The link may be mistyped, or its owner turned the page off. Ask them for a new link.</p>
        {:else if error.status === 429}
          <h1 class="t-display-m">Too many visits from here</h1>
          <p class="muted">Try again in {Math.max(1, Math.ceil((error.retryAfter || 60) / 60))} minutes.</p>
        {:else}
          <h1 class="t-display-m">The page did not load</h1>
          <p class="muted">Fluyo could not reach the server. Try again in a moment.</p>
          <p><button type="button" class="btn btn-l press focus" onclick={() => load()}>Try again</button></p>
        {/if}
      </section>
    {:else if !offers}
      <Skeleton label="Loading the free times" />
    {:else}
      <div class="layout fluyo-layout">
        <header class="intro fluyo-intro">
          <span class="fluyo-logo" aria-hidden="true"></span>
          <Avatar person={host} size="xl" self />
          <div class="who">
            <span class="muted t-small fluyo-host">{host}</span>
            <h1 class="t-display-l title fluyo-title">{offers.title || `Book a time with ${host}`}</h1>
          </div>
          {#if offers.lengths.length > 1}
            <div role="group" aria-label="Length" class="segments fluyo-lengths">
              {#each offers.lengths as m (m)}
                <button type="button" aria-pressed={m === minutes} class="segment press focus fluyo-length" class:on={m === minutes} disabled={!!booked} onclick={() => length(m)}>{lengthLabel(m)}</button>
              {/each}
            </div>
          {:else}
            <span class="line fluyo-line"><Icon name="toreply" class="icon-m" />{lengthLabel(minutes)}</span>
          {/if}
          <span class="line fluyo-line"><Icon name="wave" class="icon-m" />Times in {city(tz)} time</span>
        </header>

        <section class="card box book-box main fluyo-card" aria-label="Pick a time">
          {#if booked}
            <div role="status" class="done fluyo-done">
              <span class="tick" aria-hidden="true"><Icon name="check" class="icon-l" /></span>
              <h2 class="t-display-m" data-testid="booked">Booked: {dayLong(dayOf(booked.start, tz))}, {clock(booked.start, tz)}–{clock(booked.end, tz)}</h2>
              <span class="muted">{city(tz)} time.</span>
              <div class="facts">
                <span class="line fluyo-line"><Icon name="unread" class="icon-m" />An invitation is on its way to {booked.email}. Accept it to put the meeting in your calendar.</span>
                <span class="line fluyo-line"><Icon name="remind" class="icon-m" />{first}’s calendar has it already.</span>
              </div>
              <span class="muted t-small">To change the time, reply to the invitation.</span>
            </div>
          {:else if step === "details" && picked}
            <form class="details fluyo-details" onsubmit={book}>
              <button type="button" class="back-link t-small focus fluyo-back" onclick={() => (step = "pick")}><Icon name="back" />Pick another time</button>
              <h2 class="t-display-s">{dayLong(picked.day)}, {picked.time}–{end(picked)}</h2>
              <div class="fields fluyo-fields">
                <label class="field t-small fluyo-field">Your name<input type="text" required maxlength="200" autocomplete="name" bind:value={name} class="input focus fluyo-input" /></label>
                <label class="field t-small fluyo-field">Your mail address<input type="email" required maxlength="320" autocomplete="email" bind:value={email} class="input focus fluyo-input" /></label>
              </div>
              {#if sendError}<p class="error t-small" role="alert">{sendError}</p>{/if}
              <div class="actions fluyo-actions">
                <button type="submit" class="btn btn-primary btn-l press focus go fluyo-submit" disabled={sending}>{sending ? "Booking" : `Book ${picked.time}`}</button>
                <span class="muted t-small">You get an invitation by mail.</span>
              </div>
            </form>
          {:else}
            <div class="month fluyo-month">
              <div class="month-head fluyo-month-head">
                <h2 class="t-ui strong grow">{monthName(year, month)}</h2>
                <button type="button" aria-label="Previous month" class="round press focus fluyo-month-nav" disabled={shown <= thisMonth} onclick={() => shift(-1)}><Icon name="back" class="icon-m" /></button>
                <button type="button" aria-label="Next month" class="round press focus flip fluyo-month-nav" disabled={shown >= lastMonth} onclick={() => shift(1)}><Icon name="back" class="icon-m" /></button>
              </div>
              <div role="grid" aria-label={monthName(year, month)} class="grid fluyo-days">
                {#each weekdays as w (w.key)}<span class="dow t-caption muted">{w.short}</span>{/each}
                {#each monthGrid(year, month) as d, i (d ?? `pad${i}`)}
                  {#if d && days.has(d)}
                    <button type="button" aria-label={`${dayLong(d)}${d === day ? ", picked" : ""}`} aria-pressed={d === day} class="date press focus fluyo-day" class:picked={d === day}
                      onclick={() => { day = d; picked = null; }}>{Number(d.slice(8))}</button>
                  {:else if d}
                    <span class="date off">{Number(d.slice(8))}</span>
                  {:else}<span></span>{/if}
                {/each}
              </div>
              {#if !day}<p class="muted t-small">No free times this month. Try the next one, or write to {first}.</p>{/if}
            </div>
            <div class="times fluyo-times">
              {#if taken}
                <div role="status" class="taken fluyo-taken">
                  <Icon name="alert" class="icon-m" />
                  <span class="taken-text"><span class="strong">{taken} is no longer free</span><span class="t-small">Someone booked it just now. Pick another time.</span></span>
                </div>
              {/if}
              {#if day}
                <h2 class="t-ui strong">{dayHeading(day)}</h2>
                {#each [["Morning", morning], ["Afternoon", afternoon]] as const as [label, list] (label)}
                  <span class="t-small strong label fluyo-label">{label}</span>
                  {#if list.length}
                    <div class="slots fluyo-slots">
                      {#each list as s (s.start)}
                        <button type="button" aria-pressed={picked?.start === s.start} class="slot press focus fluyo-slot" class:on={picked?.start === s.start} onclick={() => (picked = s)}>{s.time}</button>
                      {/each}
                    </div>
                  {:else}<span class="muted t-small">No times left</span>{/if}
                {/each}
                <button type="button" class="btn btn-primary btn-l press focus next fluyo-next" disabled={!picked} onclick={() => { taken = ""; step = "details"; }}>Next: your details</button>
              {/if}
            </div>
          {/if}
        </section>
      </div>
      <p class="foot t-small muted fluyo-privacy">Booked through Fluyo. This page shows only free or taken; {first}’s calendar stays private. Your name and address go only to {first}.</p>
    {/if}
  </div>
</div>

{#snippet offered()}
  {#if error}
    <section class="card box book-box gone fluyo-card fluyo-message" role="alert">
      {#if error.status === 404}
        <h1 class="t-display-m">These times are not available</h1>
        <p class="muted">The link may be mistyped. Reply to the mail to ask for other times.</p>
      {:else if error.status === 410}
        <h1 class="t-display-m">These times have passed</h1>
        <p class="muted">The link worked until the day of the last time. Reply to the mail to ask for new times.</p>
      {:else if error.status === 429}
        <h1 class="t-display-m">Too many visits from here</h1>
        <p class="muted">Try again in {Math.max(1, Math.ceil((error.retryAfter || 60) / 60))} minutes.</p>
      {:else}
        <h1 class="t-display-m">The page did not load</h1>
        <p class="muted">Fluyo could not reach the server. Try again in a moment.</p>
        <p><button type="button" class="btn btn-l press focus" onclick={() => loadOffer()}>Try again</button></p>
      {/if}
    </section>
  {:else if !offer}
    <Skeleton label="Loading the times" />
  {:else}
    <section class="card box book-box offer-card fluyo-card" class:stacked={narrow.current} aria-label={offer.title}>
      <header class="offer-intro fluyo-intro">
        <span class="fluyo-logo" aria-hidden="true"></span>
        <Avatar person={offer.name} size="xl" self />
        <div class="who">
          <span class="muted t-small fluyo-host">{offer.name}</span>
          <h1 class="t-display-l title fluyo-title">{offer.title}</h1>
        </div>
        <span class="line fluyo-line"><Icon name="toreply" class="icon-m" />{lengthLabel(offer.minutes)}</span>
        {#if offer.subject}<span class="line fluyo-line"><Icon name="mail" class="icon-m" />From {offerFirst}’s mail of {mailDay}, “{offer.subject}”</span>{/if}
        <span class="line fluyo-line"><Icon name="wave" class="icon-m" />{otherZone === "the same time" ? `Times in ${city(mine)} time.` : `Times in your time, ${city(mine)}. ${offerFirst} is in ${city(offer.timeZone)}, ${otherZone}.`}</span>
      </header>
      <div class="offer-main fluyo-offer-times">
        {#if booked}
          <div role="status" class="done fluyo-done">
            <span class="tick" aria-hidden="true"><Icon name="check" class="icon-l" /></span>
            <h2 class="t-display-m" data-testid="booked">Booked: {dayLong(dayOf(booked.start, mine))}, {clock(booked.start, mine)}–{clock(booked.end, mine)}</h2>
            <span class="muted">{otherZone === "the same time" ? `${city(mine)} time.` : `Your time, ${city(mine)}. For ${offerFirst} it is ${clock(booked.start, offer.timeZone)} in ${city(offer.timeZone)}.`}</span>
            <div class="facts">
              <span class="line fluyo-line"><Icon name="unread" class="icon-m" />An invitation is on its way to {booked.email}. Accept it to put the meeting in your calendar.</span>
              <span class="line fluyo-line"><Icon name="calendar" class="icon-m" />{offerFirst}’s calendar has it already.{offer.options.length > 1 ? " The other times in the mail are released." : ""}</span>
            </div>
            <span class="muted t-small">To change the time, reply to {offerFirst}’s mail.</span>
          </div>
        {:else if offer.booked}
          <div role="status" class="done fluyo-done">
            <h2 class="t-display-m">One of these times is booked</h2>
            <span class="muted">The other times in {offerFirst}’s mail are released. To change it, reply to the mail.</span>
          </div>
        {:else}
          <form class="details fluyo-details" onsubmit={bookOffered}>
            {#if gone}
              <div role="status" class="taken fluyo-taken" data-testid="offer-taken">
                <Icon name="alert" class="icon-m" />
                <span class="taken-text"><span class="strong">{gone} is no longer free</span>
                  <span class="t-small">{offer.options.some((o) => o.free) ? `${offerFirst}’s calendar filled up since the mail. These times from it are still open.` : `${offerFirst}’s calendar filled up since the mail. Reply to it to ask for other times.`}</span></span>
              </div>
            {/if}
            <h2 class="t-ui strong">{gone ? `Still open from ${offerFirst}’s mail` : `Times from ${offerFirst}’s mail`}</h2>
            {#each offerDays as [day, list] (day)}
              <div class="offer-day fluyo-offer-day">
                <span class="t-small strong label fluyo-label">{dayLong(day)}</span>
                <div class="offer-slots fluyo-slots">
                  {#each list as s (s.start)}
                    <button type="button" aria-pressed={chosen === s.start} class="slot press focus fluyo-slot" class:on={chosen === s.start} class:struck={!free(s.start)}
                      disabled={!free(s.start)} onclick={() => (chosen = s.start)}>{s.time}</button>
                  {/each}
                </div>
              </div>
            {/each}
            <div class="offer-form fluyo-offer-form">
              {#if offer.guest?.name || offer.guest?.email}<span class="muted t-small">Filled in from {offerFirst}’s mail. Change them if someone else will join.</span>{/if}
              <div class="fields fluyo-fields">
                <label class="field t-small fluyo-field">Your name<input type="text" required maxlength="200" autocomplete="name" bind:value={name} class="input focus fluyo-input" /></label>
                <label class="field t-small fluyo-field">Your mail address<input type="email" required maxlength="320" autocomplete="email" bind:value={email} class="input focus fluyo-input" /></label>
              </div>
              {#if sendError}<p class="error t-small" role="alert">{sendError}</p>{/if}
              <div class="actions fluyo-actions">
                <button type="submit" class="btn btn-l press focus fluyo-submit" class:btn-primary={!!chosen} disabled={!chosen || sending}>{sending ? "Booking" : chosen ? `Book ${label(chosen)}` : "Pick a time"}</button>
                <span class="muted t-small">{chosen ? "The meeting lands in both calendars at once." : "Nothing is booked yet."}</span>
              </div>
            </div>
          </form>
        {/if}
      </div>
    </section>
    <p class="foot t-small muted fluyo-privacy">Booked through Fluyo. This page shows only free or taken; {offerFirst}’s calendar stays private. Your name and address go only to {offerFirst}.</p>
  {/if}
{/snippet}

<style>
  /* The logo place: empty until a style sheet gives it a picture (docs/booking-style.md). Without specificity, so any sheet's rule wins. */
  :global(:where(.fluyo-logo)) { display: none; }
  .offer-card { display: flex; flex-wrap: wrap; gap: var(--space-8); }
  .offer-intro { flex: 0 1 var(--pile-min); display: flex; flex-direction: column; gap: var(--space-4); padding-right: var(--space-8); border-right: var(--hairline) solid var(--divider); min-width: 0; }
  .stacked .offer-intro { flex-basis: 100%; padding-right: 0; border-right: 0; }
  .offer-main { flex: 1 1 var(--page-basis); min-width: 0; display: flex; flex-direction: column; }
  .offer-day { display: flex; flex-direction: column; gap: var(--space-2); }
  .offer-slots { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .offer-slots .slot { min-width: calc(var(--space-16) * 1.5); padding: 0 var(--space-4); }
  .slot.struck { border-color: var(--border); color: var(--muted); text-decoration: line-through; cursor: default; }
  .offer-form { display: flex; flex-direction: column; gap: var(--space-3); padding-top: var(--space-4); border-top: var(--hairline) solid var(--divider); }
  .ground { min-height: 100vh; box-sizing: border-box; padding: var(--space-14) var(--space-16); background: var(--ground); color: var(--ink); position: relative; }
  .corner { position: absolute; top: var(--space-2); right: var(--space-4); z-index: 5; }
  .frame { max-width: var(--decide-max); margin: 0 auto; display: flex; flex-direction: column; gap: var(--space-6); }
  .layout { display: flex; flex-wrap: wrap; gap: var(--space-6) var(--space-10); align-items: flex-start; }
  .intro { flex: 1 1 var(--hint-text-basis); display: flex; flex-direction: column; gap: var(--space-4); min-width: 0; }
  .who { display: flex; flex-direction: column; gap: calc(var(--hairline) * 2); }
  .title { margin: 0; }
  .line { display: flex; gap: var(--space-3); color: var(--ink-2); }
  .line :global(svg) { flex: none; color: var(--muted); margin-top: calc(var(--hairline) * 2); }
  .segments { display: inline-flex; align-self: flex-start; padding: calc(var(--hairline) * 3); border-radius: var(--radius-pill); background: var(--surface-chip); }
  .segment { min-height: var(--control-s); padding: 0 var(--space-4); border: 0; border-radius: var(--radius-pill); background: transparent; color: var(--ink-2); font: inherit; font-size: var(--small-size); font-weight: var(--ui-weight); cursor: pointer; }
  .segment.on { background: var(--surface); color: var(--ink); box-shadow: var(--shadow-raised); }
  .box { padding: var(--space-6) var(--space-7); }
  .main { flex: 999 1 var(--page-basis); min-width: 0; display: flex; flex-wrap: wrap; gap: var(--space-8); }
  .month { flex: 1 1 var(--pile-min); min-width: 0; display: flex; flex-direction: column; gap: var(--space-4); }
  .month-head { display: flex; align-items: center; gap: var(--space-1); }
  .grow { flex: 1; }
  .strong { margin: 0; font-weight: var(--ui-weight); }
  .round { width: var(--control-l); height: var(--control-l); display: flex; align-items: center; justify-content: center; border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: var(--ink); cursor: pointer; }
  .round:disabled { color: var(--muted); cursor: default; opacity: .5; }
  .flip :global(svg) { transform: scaleX(-1); }
  .grid { display: grid; grid-template-columns: repeat(7, minmax(0, 1fr)); gap: var(--space-1); text-align: center; }
  .dow { padding-bottom: var(--space-1); }
  .date { aspect-ratio: 1; min-height: var(--control-m); display: flex; align-items: center; justify-content: center; border: 0; border-radius: var(--radius-pill); font: inherit; font-size: var(--body-size); }
  button.date { background: var(--accent-tint); color: var(--accent-ink); font-weight: var(--ui-weight); cursor: pointer; }
  button.date.picked { background: var(--accent); color: var(--on-accent); }
  .off { color: var(--muted); }
  .times { flex: 1 1 var(--hint-text-basis); min-width: 0; display: flex; flex-direction: column; gap: var(--space-3); }
  .label { color: var(--label); margin-top: var(--space-1); }
  .slots { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--space-2); }
  .slot { min-height: var(--control-l); border: var(--hairline) solid var(--border-control); border-radius: var(--radius-row); background: var(--surface); color: var(--ink); font: inherit; font-weight: var(--ui-weight); font-variant-numeric: tabular-nums; cursor: pointer; }
  .slot.on { border-color: var(--accent); background: var(--accent); color: var(--on-accent); }
  .next { align-self: flex-start; margin-top: var(--space-2); }
  .taken { display: flex; gap: var(--space-3); align-items: flex-start; padding: var(--space-3) var(--space-4); border-radius: var(--radius-row); background: var(--status-remind-bg); color: var(--status-remind-fg); }
  .taken :global(svg) { flex: none; margin-top: calc(var(--hairline) * 2); }
  .taken-text { display: flex; flex-direction: column; }
  .details { flex: 1 1 100%; display: flex; flex-direction: column; gap: var(--space-4); }
  .details h2 { margin: 0; }
  .back-link { align-self: flex-start; display: inline-flex; align-items: center; gap: var(--space-1); padding: 0; border: 0; background: transparent; color: var(--accent); font: inherit; cursor: pointer; }
  .fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(var(--step-basis), 100%), 1fr)); gap: var(--space-3); }
  .field { display: flex; flex-direction: column; gap: var(--space-1); font-weight: var(--ui-weight); color: var(--ink-2); }
  .input { min-height: var(--control-l); padding: 0 var(--space-3); box-sizing: border-box; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-row); background: var(--surface); font: inherit; font-size: var(--body-size); font-weight: normal; color: var(--ink); }
  .actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
  .error { margin: 0; color: var(--status-error-fg); }
  .done { flex: 1 1 100%; display: flex; flex-direction: column; gap: var(--space-4); }
  .done h2 { margin: 0; }
  .tick { width: var(--space-14); height: var(--space-14); display: flex; align-items: center; justify-content: center; border-radius: 50%; background: var(--accent); color: var(--on-accent); }
  .facts { display: flex; flex-direction: column; gap: var(--space-3); padding: var(--space-4) 0; border-top: var(--hairline) solid var(--divider); border-bottom: var(--hairline) solid var(--divider); }
  .gone { display: flex; flex-direction: column; gap: var(--space-3); }
  .gone h1, .gone p { margin: 0; }
  .foot { margin: 0; text-align: center; }
</style>
