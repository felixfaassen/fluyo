<script lang="ts">
  import type { Summary } from "../lib/api";
  import { listTime, senderName, shortName } from "../lib/format";
  import { marks, placeName } from "../lib/search";
  import { cursor, go } from "../lib/state.svelte";
  import Avatar from "./Avatar.svelte";
  import Icon from "./Icon.svelte";
  import StatusPill from "./StatusPill.svelte";

  // A search result (row 13 of the canvas): a conversation with its place and piles as pills, the
  // searched words highlighted, and the attachments whose names hold one.
  let { m, words }: { m: Summary; words: string[] } = $props();
  const href = $derived(`/message/${encodeURIComponent(m.id)}${m.in === "trash" ? "?trash=true" : ""}`);
  const people = $derived(m.participants?.length ? m.participants : (m.from ?? []));
  const who = $derived(people.map((a) => a.name || a.email).join(", ") || senderName(m.from));
  const count = $derived(m.count ?? 1);
  const line = $derived(count > 1 && m.from?.[0] ? `${shortName(m.from[0])}: ${m.preview}` : m.preview);
  const place = $derived(placeName(m));

  function open(e: MouseEvent) {
    if (e.metaKey || e.ctrlKey || e.shiftKey) return;
    e.preventDefault();
    go(href);
  }
</script>

{#snippet hl(text: string)}{#each marks(text, words) as p, i (i)}{#if p.hit}<mark>{p.t}</mark>{:else}{p.t}{/if}{/each}{/snippet}

<a {href} onclick={open} class="row row-hover focus" class:sel={cursor.id === m.id} data-row={m.id} data-label={`${who}, ${m.subject || "(no subject)"}`} data-testid="search-row">
  <Avatar person={who} />
  <span class="text">
    <span class="line">
      <span class="name">{@render hl(who)}</span>
      {#if count > 1}<span class="badge t-caption"><span class="sr">,&nbsp;</span>{count}<span class="sr">&nbsp;messages</span></span>{/if}
      {#if place}<span class="place t-caption" data-testid="place-pill"><span class="sr">In&nbsp;</span>{place}</span>{/if}
      {#each m.piles ?? [] as p (p)}<StatusPill kind={p} />{/each}
    </span>
    <span class="t-body-strong">{@render hl(m.subject || "(no subject)")}</span>
    <span class="muted ellipsis">{@render hl(line)}</span>
    {#if m.matches?.length}
      <span class="files">
        {#each m.matches as f (f)}<span class="file t-small"><Icon name="attach" /><span>{@render hl(f)}</span></span>{/each}
      </span>
    {/if}
  </span>
  <span class="t-small muted time">{#if m.hasAttachment}<span class="clip" data-testid="has-file"><Icon name="attach" /><span class="sr">Has a file, </span></span>{/if}{listTime(m.receivedAt, new Date())}</span>
</a>

<style>
  .row {
    display: grid; grid-template-columns: var(--avatar-l) minmax(0, 1fr) auto; gap: var(--space-3); align-items: start;
    padding: var(--space-4) var(--space-5); border: var(--hairline) solid transparent; border-top-color: var(--divider);
    color: var(--ink); text-decoration: none;
  }
  .row:first-child { border-top-color: transparent; }
  .row:hover { color: var(--ink); }
  .text { display: flex; flex-direction: column; gap: var(--space-1); min-width: 0; }
  .line { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-1) var(--space-2); min-width: 0; }
  .name { font-weight: var(--body-strong-weight); min-width: 0; }
  .badge {
    flex: none; min-width: var(--badge); padding: 0 var(--space-2); border-radius: var(--radius-pill);
    background: var(--divider); color: var(--ink-2); line-height: var(--badge); text-align: center;
  }
  .place {
    flex: none; padding: 0 var(--space-2); border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill);
    background: var(--status-stream-bg); color: var(--status-stream-fg); white-space: nowrap;
  }
  .files { display: flex; flex-wrap: wrap; gap: var(--space-2); margin-top: var(--space-1); }
  .file {
    display: inline-flex; align-items: center; gap: var(--space-1); padding: var(--hairline) var(--space-2);
    border-radius: var(--radius-pill); background: var(--surface-chip); color: var(--ink-2);
  }
  mark { padding: 0; border-radius: var(--hairline); background: var(--accent-tint); color: inherit; }
  .time { display: inline-flex; align-items: center; gap: var(--space-1); white-space: nowrap; }
  .clip { display: inline-flex; }
  @media (hover: hover) { .row.sel { background: var(--surface-focus); border-color: var(--accent); } }
</style>
