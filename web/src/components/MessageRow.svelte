<script lang="ts">
  import type { Summary } from "../lib/api";
  import { listTime, senderName } from "../lib/format";
  import { go } from "../lib/state.svelte";
  import Avatar from "./Avatar.svelte";

  // A new (unread) row sits in the list card; a seen row stands on the ground and lights up on hover.
  let { m, first = false }: { m: Summary; first?: boolean } = $props();
  const href = $derived(`/message/${encodeURIComponent(m.id)}`);
  const who = $derived(senderName(m.from));

  function open(e: MouseEvent) {
    if (e.metaKey || e.ctrlKey || e.shiftKey) return;
    e.preventDefault();
    go(href);
  }
</script>

{#if m.unread}
  <a {href} onclick={open} class="row new focus" class:first data-testid="message-row">
    <Avatar person={who} />
    <span class="text">
      <span class="line"><span class="dot" aria-hidden="true"></span><span class="sr">New. </span><span class="t-body-strong">{who}</span></span>
      <span class="t-body-strong">{m.subject || "(no subject)"}</span>
      <span class="muted ellipsis">{m.preview}</span>
    </span>
    <span class="t-small muted time">{listTime(m.receivedAt, new Date())}</span>
  </a>
{:else}
  <a {href} onclick={open} class="row seen row-hover focus" data-testid="message-row">
    <Avatar person={who} />
    <span class="text">
      <span class="who">{who}</span>
      <span class="ellipsis">{m.subject || "(no subject)"} <span class="muted">· {m.preview}</span></span>
    </span>
    <span class="t-small muted time">{listTime(m.receivedAt, new Date())}</span>
  </a>
{/if}

<style>
  .row {
    display: grid; grid-template-columns: var(--avatar-l) minmax(0, 1fr) auto; gap: var(--space-4); align-items: start;
    border: var(--hairline) solid transparent; text-decoration: none; color: var(--ink);
  }
  .row:hover { color: var(--ink); }
  .new { padding: var(--space-5); border-top-color: var(--divider); }
  .new.first { border-top-color: transparent; border-radius: var(--radius-card) var(--radius-card) 0 0; }
  .seen { padding: var(--space-3) var(--space-5); border-radius: var(--radius-row); color: var(--ink-2); }
  .text { display: flex; flex-direction: column; gap: var(--space-1); min-width: 0; }
  .line { display: flex; align-items: center; gap: var(--space-2); }
  .dot { width: var(--dot); height: var(--dot); border-radius: 50%; background: var(--accent); }
  .who { font-weight: var(--ui-weight); color: var(--ink); }
  .time { white-space: nowrap; }
</style>
