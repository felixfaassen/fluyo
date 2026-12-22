<script lang="ts">
  import type { OfferMade } from "../lib/api";
  import { byDay, city, dayLong } from "../lib/booking";
  import { zone } from "../lib/calendar";
  import Icon from "./Icon.svelte";

  // The times inserted in a new message (Calendar canvas row 7), as a card in the text: the options per day, each a
  // link, with Change times and a button to take them out, and the text after them. The mail carries
  // them as text, one link per time, which Fluyo sends as buttons in its HTML part.
  let { offer = $bindable(), text = $bindable(), after = $bindable(), onchange }: {
    offer: OfferMade | null; text: string; after: string; onchange: () => void;
  } = $props();

  const days = $derived(offer ? [...byDay(offer.options.map((o) => ({ start: o, end: o })), zone()).entries()] : []);
  function remove() {
    text = [text.replace(/\n+$/, ""), after.replace(/^\n+/, "")].filter(Boolean).join("\n\n");
    [offer, after] = [null, ""];
  }
</script>

{#if offer}
<section class="offer" aria-labelledby="offer-title" data-testid="offer-block">
  <div class="offer-head">
    <span id="offer-title" class="t-body-strong grow">{offer.title}</span>
    <button type="button" class="btn btn-s press focus" onclick={onchange}>Change times</button>
    <button type="button" class="chip-x press focus" aria-label="Remove the times" onclick={remove}><Icon name="close" /></button>
  </div>
  {#each days as [day, slots] (day)}
    <div class="offer-day">
      <span class="t-small label">{dayLong(day)}</span>
      <div class="offer-times">{#each slots as t (t.start)}<a class="offer-time press focus" href={offer.urls[offer.options.indexOf(t.start)]} target="_blank" rel="noopener">{t.time}</a>{/each}</div>
    </div>
  {/each}
  <span class="t-small muted">{city(zone())} time. Each time is a plain link, so it works in any mail app, also without Fluyo: one click opens that time on your booking page. HTML mail shows the times as buttons.</span>
</section>
<label for="new-after" class="sr">Message, after the times</label>
<textarea id="new-after" rows="4" class="body focus" bind:value={after} data-testid="body-after"></textarea>
{/if}

<style>
  .body {
    width: 100%; padding: var(--space-2); resize: vertical; border: var(--hairline) solid transparent; border-radius: var(--radius-input);
    font-family: inherit; font-size: var(--body-l-size); line-height: var(--body-l-line); color: var(--ink); background: transparent;
  }
  .offer {
    display: flex; flex-direction: column; gap: var(--space-3); padding: var(--space-4) var(--space-5); margin: 0 var(--space-2);
    border: var(--hairline) solid var(--border-control); border-radius: var(--radius-card); background: var(--ground); box-shadow: 0 0 0 calc(var(--hairline) * 3) var(--accent-tint);
  }
  .offer-head { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .grow { flex: 1 1 var(--step-basis); }
  .chip-x { width: var(--control-s); height: var(--control-s); display: flex; align-items: center; justify-content: center; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); background: var(--surface); color: var(--ink-2); cursor: pointer; }
  .offer-day { display: flex; flex-direction: column; gap: var(--space-2); }
  .label { font-weight: var(--body-strong-weight); color: var(--label); }
  .offer-times { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .offer-time {
    display: inline-flex; align-items: center; justify-content: center; min-width: var(--space-16); min-height: var(--control-m); padding: 0 var(--space-4);
    border: var(--hairline) solid var(--accent); border-radius: var(--radius-row); color: var(--accent); text-decoration: none; font-weight: var(--body-strong-weight); font-variant-numeric: tabular-nums;
  }
</style>
