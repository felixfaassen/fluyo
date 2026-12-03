<script lang="ts">
  import { go } from "../lib/state.svelte";
  import Icon, { type IconName } from "./Icon.svelte";

  // Without href the item is a placeholder for a place a later release builds (Remind me).
  let { href, icon, label, current = false, count = 0, badge = false }: {
    href?: string; icon: IconName; label: string; current?: boolean; count?: number; badge?: boolean;
  } = $props();

  function open(e: MouseEvent) {
    if (!href || e.metaKey || e.ctrlKey || e.shiftKey) return;
    e.preventDefault();
    go(href);
  }
</script>

{#if href}
  <a {href} onclick={open} aria-current={current ? "page" : undefined} class="item t-ui press focus" class:current>
    <Icon name={icon} class="icon-m" />{label}
    {#if count}<span class={badge ? "badge t-caption" : "count"}>{count}</span>{/if}
  </a>
{:else}
  <span class="item t-ui placeholder" aria-disabled="true" title="Coming in a later release"><Icon name={icon} class="icon-m" />{label}</span>
{/if}

<style>
  .item {
    display: flex; align-items: center; gap: var(--space-3);
    min-height: var(--control-l); padding: 0 var(--space-3);
    border: var(--hairline) solid transparent; border-radius: var(--radius-input);
    color: var(--ink-2); text-decoration: none;
  }
  .item:hover { color: var(--ink); }
  .current { background: var(--surface); color: var(--ink); font-weight: var(--body-strong-weight); }
  .placeholder { opacity: .55; }
  .count { margin-left: auto; color: var(--muted); }
  .current .count { color: var(--accent); }
  .badge {
    margin-left: auto; min-width: var(--badge); padding: 0 var(--space-2);
    border-radius: var(--radius-pill); background: var(--accent-tint); color: var(--accent-ink);
    text-align: center; line-height: var(--badge); font-weight: var(--body-strong-weight);
  }
</style>
