<script lang="ts">
  import { untrack } from "svelte";
  import Avatar from "../components/Avatar.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { listTime } from "../lib/format";
  import { drafts, go, loadDrafts } from "../lib/state.svelte";

  // Drafts, next to row 5 of the Mail canvas: the messages started and not sent, newest first, in Fluyo
  // or any other mail app. A row opens New message with the draft.
  $effect(() => untrack(() => void loadDrafts()));
  const href = (id: string) => `/compose/${encodeURIComponent(id)}`;
  function open(e: MouseEvent, id: string) {
    if (e.metaKey || e.ctrlKey || e.shiftKey) return;
    e.preventDefault();
    go(href(id));
  }
  const n = $derived(drafts.items.length);
</script>

<div class="column">
  <header class="title">
    <h1 class="t-display-xl page-title">Drafts</h1>
    <p class="muted">Messages you started and did not send yet. Fluyo saves them as you write; your other mail apps show them too.</p>
  </header>

  {#if drafts.error && !n}
    <States title="Drafts did not load" text="Fluyo could not reach the mail server. Your drafts are safe. Try again in a moment." error={drafts.error} onretry={loadDrafts} action="Back to Inbox" href="/" />
  {:else if drafts.loading && !drafts.loaded}
    <section aria-busy="true" class="group">
      <h2 class="section-title">Drafts</h2>
      <Skeleton label="Loading Drafts" />
    </section>
  {:else if !n}
    <States title="No drafts" art="letter" text="A message you start and do not send waits here. Write starts one." action="Write a message" href="/compose" />
  {:else}
    <section aria-labelledby="drafts-h" class="group rows">
      <h2 id="drafts-h" class="section-title">Drafts</h2>
      {#each drafts.items as d (d.id)}
        {@const who = (d.to ?? []).map((a) => a.name || a.email).join(", ") || "No recipient yet"}
        <a href={href(d.id)} onclick={(e) => open(e, d.id)} class="row row-hover focus" data-row={d.id} data-label={`Draft to ${who}, ${d.subject || "(no subject)"}`} data-testid="draft-row">
          <span class="faces" aria-hidden="true">
            {#if (d.to ?? []).length > 1}
              {#each (d.to ?? []).slice(0, 2) as p (p.email)}<Avatar person={p.name || p.email} size="s" />{/each}
            {:else}
              <Avatar person={who} />
            {/if}
          </span>
          <span class="text">
            <span class="line"><span class="name">{who}</span><span class="pill t-caption">Draft</span></span>
            <span class="ellipsis">{d.subject || "(no subject)"}{#if d.preview}<span class="muted">{` · ${d.preview}`}</span>{/if}</span>
          </span>
          <span class="t-small muted time">{listTime(d.savedAt, new Date())}</span>
        </a>
      {/each}
    </section>
    <p class="t-small muted">{n === 1 ? "1 draft" : `${n} drafts`}. Sending one, or Discard, takes it out of Drafts.</p>
  {/if}
</div>

<style>
  .title { display: flex; flex-direction: column; gap: var(--space-1); }
  .title p { max-width: var(--measure-body); }
  .group { display: flex; flex-direction: column; }
  .rows { gap: var(--space-1); }
  .rows h2 { margin-bottom: var(--space-2); }
  .row {
    display: grid; grid-template-columns: calc(var(--avatar-s) * 2 - var(--space-2)) minmax(0, 1fr) auto; gap: var(--space-3); align-items: start;
    padding: var(--space-3) var(--space-5); border: var(--hairline) solid transparent; border-radius: var(--radius-row);
    text-decoration: none; color: var(--ink-2);
  }
  .row:hover { color: var(--ink-2); }
  .faces { display: flex; height: var(--avatar-l); }
  .faces :global(.avatar.s) { margin-top: var(--space-1); }
  .faces :global(.avatar.s + .avatar.s) { margin-left: calc(var(--space-2) * -1); }
  .text { display: flex; flex-direction: column; gap: var(--space-1); min-width: 0; }
  .line { display: flex; flex-wrap: wrap; align-items: baseline; gap: var(--space-1) var(--space-2); min-width: 0; }
  .name { font-weight: var(--ui-weight); color: var(--ink); min-width: 0; }
  .pill { padding: 0 var(--space-2); border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); color: var(--ink-2); background: var(--surface); }
  .time { white-space: nowrap; }
</style>
