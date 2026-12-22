<script lang="ts">
  import { api, type Address, type ApiError, type Booked, type CalEvent, type OfferPage } from "../lib/api";
  import { city, clock, dayLong, dayOf } from "../lib/booking";
  import { clashes, timeSpan, zone } from "../lib/calendar";
  import { compared } from "../lib/offertime";
  import { announce, session } from "../lib/state.svelte";
  import Icon from "./Icon.svelte";

  // Times offered in a mail, as Fluyo's own web mail shows them (Calendar canvas row 7): a card above the text, each
  // time with whether your calendar is free then and a Book button. Book books it on the sender's
  // booking page with your name and address: it lands in their calendar, you get the invitation, and
  // the other times are released. The plain links in the text work too.
  let { link, to, from }: { link: string; to?: Address[] | null; from: string } = $props();
  // You, as the mail addressed you: the name it used, else your address.
  const me = $derived(to?.find((a) => a.email.toLowerCase() === session.user.toLowerCase()) ?? { email: session.user, name: "" });

  const mine = zone();
  let offer = $state<OfferPage | null>(null);
  let clash = $state<Record<string, CalEvent | undefined>>({});
  let error = $state<ApiError | null>(null);
  let booking = $state("");
  let booked = $state<Booked | null>(null);
  let problem = $state("");

  const first = $derived((offer?.name || from).split(" ")[0]);
  const words = ["no", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve"];
  const zones = $derived(offer ? compared(mine, offer.timeZone, new Date(offer.options[0]?.start ?? Date.now())) : "");
  // The first time you are free for is the one to suggest: its button is the primary one.
  const best = $derived(offer?.options.find((o) => o.free && !clash[o.start])?.start ?? "");

  async function load() {
    try {
      const o = await api.offerPage(link);
      offer = o;
      error = null;
      if (!o.options.length) return;
      const [cals, all] = await Promise.all([api.calendars(), api.events(new Date(o.options[0].start), new Date(o.options[o.options.length - 1].end))]);
      const own = new Set(cals.filter((c) => c.mine).map((c) => c.id));
      const events = all.filter((e) => (e.calendarIds ?? []).some((id) => own.has(id)));
      clash = Object.fromEntries(o.options.map((x) => [x.start, clashes(events, new Date(x.start), new Date(x.end), "", session.user)[0]]));
    } catch (err) {
      if (!offer) error = err as ApiError;
    }
  }
  $effect(() => {
    void link;
    void load();
  });

  async function book(start: string) {
    if (booking) return;
    [booking, problem] = [start, ""];
    try {
      booked = await api.bookOffer(link, { start, name: me.name || me.email, email: me.email });
      announce(`Booked ${dayLong(dayOf(start, mine))}, ${clock(start, mine)}. The invitation is on its way.`);
    } catch (err) {
      const e = err as ApiError;
      problem = e.status === 409 ? "That time is no longer free. Pick another one." : e.status === 429 ? "Too many bookings for now. Try again later." : "The booking did not go through. Try again in a moment.";
      await load();
    } finally {
      booking = "";
    }
  }
</script>

{#if offer && !error}
  <section class="offer card" aria-labelledby={`offer-${link}`} data-testid="offer-card">
    <div class="top">
      <span class="badge" aria-hidden="true"><Icon name="calendar" class="icon-m" /></span>
      <span class="what">
        <h2 id={`offer-${link}`} class="t-body-strong">{first} offers {offer.options.length === 1 ? "a time" : `${words[offer.options.length] ?? offer.options.length} times`}</h2>
        <span class="t-small muted">{offer.minutes === 60 ? "1 hour" : `${offer.minutes} minutes`} · {zones === "the same time" ? `${city(mine)} time` : `your time, ${city(mine)}; ${first} is in ${city(offer.timeZone)}, ${zones}`}</span>
      </span>
    </div>
    {#if booked}
      <p role="status" class="done"><Icon name="check" class="icon-m" /><span><strong>Booked: {dayLong(dayOf(booked.start, mine))}, {clock(booked.start, mine)}–{clock(booked.end, mine)}.</strong> It is in {first}’s calendar; your invitation is on its way.</span></p>
    {:else if offer.booked}
      <p class="muted t-small">One of these times is booked, and the others are released. To change it, reply to the mail.</p>
    {:else}
      <ul class="rows">
        {#each offer.options as o (o.start)}
          {@const c = clash[o.start]}
          <li class="row">
            <span class="when">
              <span class="t-body-strong nums">{dayLong(dayOf(o.start, mine))}, {clock(o.start, mine)}–{clock(o.end, mine)}</span>
              <span class="note t-small" class:warn={!!c || !o.free}><span class="dot" aria-hidden="true"></span>{!o.free ? `No longer free for ${first}` : c ? `Clashes with ${c.title || "an event"}, ${timeSpan(new Date(c.start), new Date(c.end))}` : "You are free"}</span>
            </span>
            <button type="button" class="btn btn-l press focus" class:btn-primary={o.start === best} disabled={!o.free || !!booking} onclick={() => book(o.start)} data-testid="offer-book">
              {booking === o.start ? "Booking" : !o.free ? "Taken" : c ? "Book anyway" : "Book"}
            </button>
          </li>
        {/each}
      </ul>
      {#if problem}<p class="problem t-small" role="alert">{problem}</p>{/if}
      <span class="t-small muted">Book puts it in {first}’s calendar at once and sends you the invitation.{offer.options.length > 1 ? ` The other ${words[offer.options.length - 1] ?? offer.options.length - 1} ${offer.options.length === 2 ? "time is" : "times are"} released.` : ""}</span>
    {/if}
  </section>
{/if}

<style>
  .offer { display: flex; flex-direction: column; gap: var(--space-4); padding: var(--space-5) var(--space-6); max-width: var(--measure-body); }
  .top { display: flex; align-items: center; gap: var(--space-3); }
  .badge { width: var(--control-m); height: var(--control-m); flex: none; display: flex; align-items: center; justify-content: center; border-radius: var(--radius-row); background: var(--accent-tint); color: var(--accent-ink); }
  .what { display: flex; flex-direction: column; min-width: 0; }
  .what h2 { margin: 0; }
  .rows { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; }
  .row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-4); padding: var(--space-3) 0; border-top: var(--hairline) solid var(--divider); }
  .when { flex: 1 1 var(--step-basis); display: flex; flex-direction: column; min-width: 0; }
  .nums { font-variant-numeric: tabular-nums; }
  .note { display: inline-flex; align-items: center; gap: var(--space-2); color: var(--ink-2); }
  .note .dot { width: var(--dot); height: var(--dot); border-radius: 50%; background: var(--accent); }
  .note.warn { color: var(--status-remind-fg); }
  .note.warn .dot { background: var(--status-remind-fg); }
  .done, .problem { margin: 0; display: flex; gap: var(--space-3); align-items: flex-start; }
  .problem { color: var(--status-error-fg); }
</style>
