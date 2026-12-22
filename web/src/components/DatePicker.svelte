<script lang="ts">
  // DatePicker of the Mail canvas: three quick moments, or a day from the month and a time.
  import { choices, confirmLabel, isoDay, monthGrid, picked } from "../lib/remind";
  import Icon from "./Icon.svelte";

  let { onpick, oncancel, busy = false }: { onpick: (at: Date) => void; oncancel: () => void; busy?: boolean } = $props();

  const now = new Date();
  const quick = choices(now);
  let pick = $state<string>(quick.find((q) => q.id === "tomorrow")!.id);
  let day = $state("");
  let time = $state("08:00");
  let month = $state(new Date(now.getFullYear(), now.getMonth(), 1));
  const weekdays = ["Mo", "Tu", "We", "Th", "Fr", "Sa", "Su"];
  const today = isoDay(now);

  const grid = $derived(monthGrid(month.getFullYear(), month.getMonth()));
  const title = $derived(month.toLocaleDateString("en-GB", { month: "long", year: "numeric" }));
  const at = $derived(pick === "cal" ? picked(day, time) : (quick.find((q) => q.id === pick)?.at ?? null));
  const valid = $derived(at !== null && at > new Date());

  function shift(n: number) {
    month = new Date(month.getFullYear(), month.getMonth() + n, 1);
  }
  function confirm() {
    if (at && valid) onpick(at);
  }
</script>

<div role="dialog" aria-labelledby="remind-title" class="picker card fade-in">
  <div class="head">
    <h2 id="remind-title" class="t-body-strong">Remind me</h2>
    <p class="t-small muted">It leaves your Inbox now and comes back at the top.</p>
  </div>
  <div class="options">
    {#each quick as q (q.id)}
      <button type="button" class="option press focus" class:on={pick === q.id} aria-pressed={pick === q.id} onclick={() => (pick = q.id)}>
        <span class="grow">{q.label}</span><span class="t-small muted">{q.when}</span>
      </button>
    {/each}
    <button type="button" class="option press focus" class:on={pick === "cal"} aria-expanded={pick === "cal"} onclick={() => (pick = "cal")}>
      <Icon name="remind" /><span class="grow">Pick a date and time</span>
    </button>
  </div>
  {#if pick === "cal"}
    <div class="cal">
      <div class="month">
        <span class="t-body-strong">{title}</span>
        <span class="nav">
          <button type="button" class="round press focus" aria-label="Previous month" disabled={month <= new Date(now.getFullYear(), now.getMonth(), 1)} onclick={() => shift(-1)}><Icon name="back" /></button>
          <button type="button" class="round press focus next" aria-label="Next month" onclick={() => shift(1)}><Icon name="back" /></button>
        </span>
      </div>
      <div role="group" aria-label={title} class="grid">
        {#each weekdays as w (w)}<span class="wd t-caption muted">{w}</span>{/each}
        {#each grid as d, i (i)}
          {#if d}
            {@const v = isoDay(d)}
            <button type="button" class="d press focus" class:on={day === v} class:today={v === today} disabled={v < today}
              aria-pressed={day === v} aria-label={d.toLocaleDateString("en-GB", { weekday: "long", day: "numeric", month: "long" })}
              onclick={() => (day = v)}>{d.getDate()}</button>
          {:else}
            <span></span>
          {/if}
        {/each}
      </div>
      <label class="at t-ui">At<input type="time" bind:value={time} class="time focus" /></label>
    </div>
  {/if}
  <div class="actions">
    <button type="button" class="btn btn-ghost press focus" onclick={oncancel}>Cancel</button>
    <button type="button" class="btn btn-primary press focus" disabled={!valid || busy} onclick={confirm}>
      <Icon name="remind" />{at && valid ? confirmLabel(at, now) : "Remind me"}
    </button>
  </div>
</div>

<style>
  .picker {
    width: var(--picker-width); max-width: 100%; padding: var(--space-5); box-shadow: var(--shadow-dialog);
    display: flex; flex-direction: column; gap: var(--space-3);
  }
  .head { display: flex; flex-direction: column; gap: var(--space-1); padding: 0 var(--space-1); }
  .options { display: flex; flex-direction: column; gap: var(--space-1); }
  .option {
    display: flex; align-items: center; gap: var(--space-3); min-height: var(--control-l); padding: 0 var(--space-3);
    border: var(--hairline) solid transparent; border-radius: var(--radius-input); background: transparent; color: var(--ink);
    font-size: var(--ui-size); font-weight: var(--ui-weight); text-align: left; cursor: pointer;
  }
  .option.on { background: var(--surface-focus); }
  .grow { flex: 1; }
  .cal { display: flex; flex-direction: column; gap: var(--space-3); padding-top: var(--space-3); border-top: var(--hairline) solid var(--divider); }
  .month { display: flex; align-items: center; justify-content: space-between; padding: 0 var(--space-1); }
  .nav { display: flex; gap: var(--space-1); }
  .round {
    display: flex; align-items: center; justify-content: center; width: var(--control-s); height: var(--control-s); padding: 0;
    border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: var(--ink-2); cursor: pointer;
  }
  .round[disabled] { color: var(--muted); cursor: default; }
  .next :global(svg) { transform: scaleX(-1); }
  .grid { display: grid; grid-template-columns: repeat(7, minmax(0, 1fr)); gap: var(--space-1); text-align: center; }
  .wd { line-height: var(--avatar-s); }
  .d {
    height: var(--control-m); padding: 0; border: var(--hairline) solid transparent; border-radius: var(--radius-pill);
    background: transparent; color: var(--ink); font-size: var(--small-size); cursor: pointer;
  }
  .d.today { border-color: var(--border-control); font-weight: var(--body-strong-weight); }
  .d.on { background: var(--accent); color: var(--on-accent); font-weight: var(--body-strong-weight); }
  .d[disabled] { color: var(--muted); cursor: default; }
  .at { display: flex; align-items: center; gap: var(--space-3); padding: 0 var(--space-1); color: var(--ink-2); }
  .time {
    min-height: var(--control-m); padding: 0 var(--space-3); border: var(--hairline) solid var(--border-control);
    border-radius: var(--radius-input); background: var(--surface); font: inherit; color: var(--ink);
  }
  .actions { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: var(--space-2); padding-top: var(--space-1); }
</style>
