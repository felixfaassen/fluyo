<script lang="ts">
  import { modal } from "../lib/modal";
  import { sheet } from "../lib/sheet";
  import Icon from "./Icon.svelte";

  // The key sheet of Mail canvas row 14, behind ? and All keys. Escape and the close button close it; focus stays
  // inside while it is open and goes back where it was after.
  let { onclose }: { onclose: () => void } = $props();
  let close = $state<HTMLButtonElement>();
  $effect(() => {
    const was = document.activeElement as HTMLElement | null;
    close?.focus();
    return () => was?.focus();
  });

  function key(e: KeyboardEvent) {
    if (e.key === "Escape") {
      e.preventDefault();
      onclose();
    } else if (e.key === "Tab") {
      // The close button is the sheet's one control: Tab keeps focus on it.
      e.preventDefault();
      close?.focus();
    }
  }
</script>

<svelte:window onkeydown={key} />

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="scrim" onclick={(e) => e.target === e.currentTarget && onclose()}>
  <div role="dialog" aria-modal="true" use:modal aria-labelledby="keys-h" aria-describedby="keys-t" class="dialog card pop-in" data-testid="key-sheet">
    <div class="top">
      <div class="intro">
        <h2 id="keys-h" class="t-display-m">Keys</h2>
        <p id="keys-t" class="t-small ink-2">The same keys as the terminal UI. They rest while you type in a field.</p>
      </div>
      <button type="button" bind:this={close} class="btn close press focus" aria-label="Close" onclick={onclose}><Icon name="close" class="icon-m" /></button>
    </div>
    <div class="groups">
      {#each sheet as g (g.title)}
        <section aria-label={g.title} class="group">
          <h3 class="section-title">{g.title}</h3>
          <dl>
            {#each g.keys as x (x.text)}
              <div class="pair">
                <dt>{#each x.k as k (k)}<kbd class="key t-caption">{k}</kbd>{/each}</dt>
                <dd class="t-small">{x.text}{#if x.fresh}<span class="new t-caption">New</span>{/if}</dd>
              </div>
            {/each}
          </dl>
        </section>
      {/each}
    </div>
  </div>
</div>

<style>
  .scrim {
    position: fixed; inset: 0; z-index: 8; display: flex; align-items: flex-start; justify-content: center;
    padding: var(--space-16) var(--space-6); background: var(--scrim); overflow-y: auto;
  }
  .dialog { width: 100%; max-width: var(--content-max); padding: var(--space-7) var(--space-8); display: flex; flex-direction: column; gap: var(--space-6); box-shadow: var(--shadow-dialog); }
  .top { display: flex; align-items: flex-start; justify-content: space-between; gap: var(--space-4); }
  .intro { display: flex; flex-direction: column; gap: var(--space-1); max-width: var(--measure-text); }
  .close { flex: none; width: var(--control-l); height: var(--control-l); padding: 0; justify-content: center; border-radius: var(--radius-pill); }
  .ink-2 { color: var(--ink-2); }
  .groups { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(var(--pile-min), 100%), 1fr)); gap: var(--space-6) var(--space-8); }
  .group { display: flex; flex-direction: column; gap: var(--space-3); }
  dl { display: flex; flex-direction: column; gap: var(--space-2); margin: 0; }
  .pair { display: grid; grid-template-columns: var(--control-l) minmax(0, 1fr); gap: var(--space-4); align-items: baseline; }
  dt { display: flex; gap: var(--space-1); }
  dd { margin: 0; display: flex; flex-wrap: wrap; align-items: baseline; gap: var(--space-2); }
  .new { padding: 0 var(--space-2); border-radius: var(--radius-pill); background: var(--accent-tint); color: var(--accent-ink); }
</style>
