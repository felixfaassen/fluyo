<script lang="ts">
  import type { Stream, Summary } from "../lib/api";
  import { listTime, senderName, shortName } from "../lib/format";
  import { cursor, go, lists, selection } from "../lib/state.svelte";
  import Icon from "./Icon.svelte";
  import Avatar from "./Avatar.svelte";
  import StatusPill from "./StatusPill.svelte";

  // One row per conversation: everyone in it, the count, the subject and the newest line. A new
  // (unread) row sits in the list card; a seen row stands on the ground and lights up on hover.
  // The checkbox puts the row in the selection; it shows on hover, on focus and while any row is ticked.
  let { m, first = false, stream, onrestore }: { m: Summary; first?: boolean; stream?: Stream; onrestore?: () => void } = $props();
  const href = $derived(`/message/${encodeURIComponent(m.id)}${stream === "trash" ? "?trash=true" : ""}`);
  const checked = $derived(selection.ids.includes(m.id));
  const sel = $derived(cursor.id === m.id);
  function tick(e: Event) {
    const on = (e.currentTarget as HTMLInputElement).checked;
    selection.ids = on ? [...selection.ids, m.id] : selection.ids.filter((x) => x !== m.id);
  }
  const people = $derived(m.participants?.length ? m.participants : (m.from ?? []));
  const who = $derived(people.map((a) => a.name || a.email).join(", ") || senderName(m.from));
  const count = $derived(m.count ?? 1);
  // The newest line names its sender once more than one person wrote.
  const line = $derived(count > 1 && m.from?.[0] ? `${shortName(m.from[0])}: ${m.preview}` : m.preview);
  const on = (s: Stream) => s !== stream && lists[s].items.some((x) => x.threadId === m.threadId);
  const pill = $derived(on("toreply") ? "toreply" : on("keep") ? "keep" : null);

  function open(e: MouseEvent) {
    if (e.metaKey || e.ctrlKey || e.shiftKey) return;
    e.preventDefault();
    go(href);
  }
</script>

{#snippet faces()}
  <span class="faces" aria-hidden="true">
    {#if people.length > 1}
      {#each people.slice(0, 2) as p (p.email)}<Avatar person={p.name || p.email} size="s" />{/each}
    {:else}
      <Avatar person={who} />
    {/if}
  </span>
{/snippet}

{#snippet head(dot: boolean)}
  <span class="name">{#if dot}<span class="dot" aria-hidden="true"></span><span class="sr">New. </span>{/if}{who}</span>
  {#if count > 1}<span class="badge t-caption"><span class="sr">,&nbsp;</span>{count}<span class="sr">&nbsp;messages</span></span>{/if}
  {#if pill}<StatusPill kind={pill} />{/if}
{/snippet}

{#snippet pick()}
  <label class="pick" class:on={selection.ids.length > 0}>
    <input type="checkbox" class="focus" {checked} onchange={tick} data-testid="select-row" /><span class="sr">Select the conversation with {who}</span>
  </label>
{/snippet}

{#snippet restore()}
  {#if onrestore}<button type="button" class="btn btn-s press focus restore" onclick={onrestore}><Icon name="restore" />Restore</button>{/if}
{/snippet}

{#if m.unread}
  <div class="wrap new" class:first class:checked class:sel data-row={m.id} data-label={`${who}, ${m.subject || "(no subject)"}`}>
  {@render pick()}
  <a {href} onclick={open} class="row focus" data-testid="message-row">
    {@render faces()}
    <span class="text">
      <span class="line">{@render head(true)}</span>
      <span class="t-body-strong">{m.subject || "(no subject)"}</span>
      <span class="muted ellipsis">{line}</span>
    </span>
    <span class="t-small muted time">{#if m.hasAttachment}<span class="clip" data-testid="has-file"><Icon name="attach" /><span class="sr">Has a file, </span></span>{/if}{listTime(m.receivedAt, new Date())}</span>
  </a>
  {@render restore()}
  </div>
{:else}
  <div class="wrap seen row-hover" class:checked class:sel data-row={m.id} data-label={`${who}, ${m.subject || "(no subject)"}`}>
  {@render pick()}
  <a {href} onclick={open} class="row focus" data-testid="message-row">
    {@render faces()}
    <span class="text">
      <span class="line">{@render head(false)}</span>
      <span class="ellipsis">{m.subject || "(no subject)"} <span class="muted">· {line}</span></span>
    </span>
    <span class="t-small muted time">{#if m.hasAttachment}<span class="clip" data-testid="has-file"><Icon name="attach" /><span class="sr">Has a file, </span></span>{/if}{listTime(m.receivedAt, new Date())}</span>
  </a>
  {@render restore()}
  </div>
{/if}

<style>
  .wrap { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-3); border: var(--hairline) solid transparent; }
  .wrap.checked { background: var(--surface-focus); }
  .pick {
    flex: none; display: flex; align-items: center; justify-content: center; width: var(--control-l); height: var(--control-l);
    margin: calc(var(--space-2) * -1) calc(var(--space-2) * -1) calc(var(--space-2) * -1) calc(var(--space-3) * -1);
    opacity: 0; cursor: pointer;
  }
  .pick input { width: var(--icon-s); height: var(--icon-s); margin: 0; accent-color: var(--accent); cursor: pointer; }
  .wrap:hover .pick, .pick:focus-within, .pick.on, .checked .pick { opacity: 1; }
  @media (hover: none) { .pick { opacity: 1; } }
  .restore { flex: none; margin-left: auto; }
  .row {
    flex: 1 1 calc(var(--pile-min) - var(--control-l)); min-width: 0; display: grid; grid-template-columns: calc(var(--avatar-s) * 2 - var(--space-2)) minmax(0, 1fr) auto; gap: var(--space-3); align-items: start;
    border: var(--hairline) solid transparent; text-decoration: none; color: var(--ink);
  }
  .wrap .row:hover { color: var(--ink); }
  .row { border-radius: var(--radius-row); }
  .new { padding: var(--space-5); border-top-color: var(--divider); }
  .new.first { border-top-color: transparent; border-radius: var(--radius-card) var(--radius-card) 0 0; }
  .seen { padding: var(--space-3) var(--space-5); border-radius: var(--radius-row); }
  .seen .row { color: var(--ink-2); }
  .faces { display: flex; height: var(--avatar-l); }
  .faces :global(.avatar.s) { margin-top: var(--space-1); }
  .faces :global(.avatar.s + .avatar.s) { margin-left: calc(var(--space-2) * -1); }
  .text { display: flex; flex-direction: column; gap: var(--space-1); min-width: 0; }
  .line { display: flex; flex-wrap: wrap; align-items: baseline; gap: var(--space-1) var(--space-2); min-width: 0; }
  .name { font-weight: var(--body-strong-weight); color: var(--ink); min-width: 0; }
  .seen .name { font-weight: var(--ui-weight); }
  .dot { display: inline-block; margin-right: var(--space-2); vertical-align: middle; width: var(--dot); height: var(--dot); border-radius: 50%; background: var(--accent); }
  .badge {
    flex: none; min-width: var(--badge); padding: 0 var(--space-2); border-radius: var(--radius-pill);
    background: var(--divider); color: var(--ink-2); line-height: var(--badge); text-align: center;
  }
  .time { display: inline-flex; align-items: center; gap: var(--space-1); white-space: nowrap; }
  .clip { display: inline-flex; }
  /* The selected row the keys act on; only where a pointer hovers, as a phone has no keys. */
  /* The row's frame is the focus mark there: the link inside drops its own ring. */
  @media (hover: hover) {
    .wrap.sel { background: var(--surface-focus); border-color: var(--accent); box-shadow: inset 0 0 0 var(--hairline) var(--accent); }
    .wrap.sel .row.focus:focus-visible { border-color: transparent !important; box-shadow: none; }
  }
</style>
