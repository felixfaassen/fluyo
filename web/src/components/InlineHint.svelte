<script lang="ts">
  // InlineHint of the design system: a short note on what a page is for; Got it folds it into a chip.
  let { title, text }: { title: string; text: string } = $props();

  const key = $derived(`fluyo.hint.${title}`);
  let closed = $state(false);
  $effect(() => {
    try {
      closed = localStorage.getItem(key) === "closed";
    } catch {
      // storage blocked: the hint shows every time
    }
  });
  function set(v: boolean) {
    closed = v;
    try {
      if (v) localStorage.setItem(key, "closed");
      else localStorage.removeItem(key);
    } catch {
      // storage blocked
    }
  }
</script>

{#snippet info(cls: string)}
  <svg class={cls} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <circle cx="12" cy="12" r="9" /><path d="M12 11v5" /><path d="M12 7.5h.01" />
  </svg>
{/snippet}

{#if closed}
  <button type="button" class="chip press focus" aria-label={`About ${title}`} onclick={() => set(false)}>{@render info("icon")}About {title}</button>
{:else}
  <div role="note" class="hint fade-in">
    <span class="mark">{@render info("icon-m")}</span>
    <p class="t-ui text"><span class="t-body-strong">{title}</span> · {text}</p>
    <button type="button" class="btn btn-s press focus" onclick={() => set(true)}>Got it</button>
  </div>
{/if}

<style>
  .hint {
    display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-4);
    padding: var(--space-3) var(--space-3) var(--space-3) var(--space-5);
    border-radius: var(--radius-card); background: var(--surface-focus); border: var(--hairline) solid var(--accent-tint);
  }
  .mark { display: flex; color: var(--accent); }
  .text { flex: 1 1 var(--hint-text-basis); }
  .chip {
    align-self: flex-start; display: inline-flex; align-items: center; gap: var(--space-2);
    min-height: var(--control-xs); padding: 0 var(--space-3) 0 var(--space-2);
    border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill);
    background: var(--surface); color: var(--ink-2); font-size: var(--small-size); font-weight: var(--ui-weight); cursor: pointer;
  }
</style>
