<script lang="ts">
  import AllKeys from "../components/AllKeys.svelte";
  import Avatar from "../components/Avatar.svelte";
  import Icon from "../components/Icon.svelte";
  import ConversationRow from "../components/ConversationRow.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import type { Stream } from "../lib/api";
  import { firstName, greeting, longDate } from "../lib/format";
  import { go, lists, load, nameOf, session, streams } from "../lib/state.svelte";

  // The Inbox greets and shows the piles; the other streams show their list, read-only for now.
  let { stream }: { stream: Stream } = $props();
  const list = $derived(lists[stream]);
  const inbox = $derived(stream === "inbox");
  // What Remind me brought back stays on top, under Back for you, until it is opened.
  const back = $derived(inbox ? list.items.filter((m) => m.back) : []);
  const fresh = $derived(list.items.filter((m) => m.unread && !back.includes(m)));
  const seen = $derived(list.items.filter((m) => !m.unread && !back.includes(m)));
  const now = new Date();
  // A pile names everyone in its conversations, once each.
  const piles = $derived(
    (["toreply", "keep"] as const)
      .map((k) => ({ key: k, items: lists[k].items, people: [...new Set(lists[k].items.flatMap((m) => (m.participants?.length ? m.participants : (m.from ?? [])).map((a) => a.name || a.email)))] }))
      .filter((p) => p.items.length > 0),
  );

  const summary = $derived.by(() => {
    const parts = [];
    if (back.length) parts.push(back.length === 1 ? "1 message is back, as you asked" : `${back.length} messages are back, as you asked`);
    if (fresh.length) parts.push(`${fresh.length} new from people you know`);
    if (lists.toreply.items.length) parts.push(`${lists.toreply.items.length} waiting for your reply`);
    if (!parts.length) return inbox && !list.loading && !list.error ? "Nothing new from people you know." : "";
    const s = parts.join(", and ");
    return s[0].toUpperCase() + s.slice(1) + ".";
  });

  function open(e: MouseEvent, href: string) {
    e.preventDefault();
    go(href);
  }
</script>

<div class="column">
  <header class="head">
    <h1 class="t-display-xl page-title">{inbox ? `${greeting(now)}, ${firstName(session.user)}` : nameOf(stream)}</h1>
    <div class="sub">{#if inbox}<p class="muted">{summary} {longDate(now)}.</p>{/if}<AllKeys /></div>
  </header>

  <nav aria-label="Streams" class="chips phone-only">
    {#each streams.slice(0, 4) as c (c.key)}
      {@const href = c.key === "inbox" ? "/" : `/stream/${c.key}`}
      <a {href} onclick={(e) => open(e, href)} aria-current={stream === c.key ? "page" : undefined} class="chip press focus" class:on={stream === c.key}>{c.name}</a>
    {/each}
  </nav>

  {#if list.error}
    <States
      title={inbox ? "Your Inbox did not load" : `${nameOf(stream)} did not load`}
      text="Fluyo could not reach the mail server. Your mail is safe. Try again in a moment."
      error={list.error}
      onretry={() => load(stream)}
      action={inbox ? "Open Updates" : "Back to Inbox"}
      href={inbox ? "/stream/updates" : "/"}
    />
  {:else if list.loading && !list.items.length}
    <section aria-busy="true" class="group">
      <h2 class="section-title">{inbox ? "New for you" : nameOf(stream)}</h2>
      <Skeleton label={`Loading ${inbox ? "your Inbox" : nameOf(stream)}`} />
    </section>
  {:else if !list.items.length}
    {#if inbox}
      <States title="All quiet" text="New mail from people you know shows up here as it arrives. Updates and Receipts wait in their own place." action="Open Updates" href="/stream/updates" />
    {:else}
      <States title="Nothing here" art="letter" text={`${nameOf(stream)} is empty.`} action="Back to Inbox" href="/" />
    {/if}
  {:else}
    {#if inbox && piles.length}
      <section aria-label="Piles" class="piles">
        {#each piles as p (p.key)}
          <a href={`/stream/${p.key}`} onclick={(e) => open(e, `/stream/${p.key}`)} class="pile card lift focus">
            <Icon name={p.key} class="icon-l accent" />
            <span class="pile-text">
              <span class="t-body-strong">{nameOf(p.key)} <span class="muted">{p.items.length}</span></span>
              <span class="t-small muted ellipsis">{p.people.join(", ")}</span>
            </span>
            <span class="faces" aria-hidden="true">
              {#each p.people.slice(0, 3) as name (name)}<Avatar person={name} size="s" />{/each}
            </span>
          </a>
        {/each}
      </section>
    {/if}
    {#if back.length}
      <section aria-labelledby="back-h" class="group">
        <h2 id="back-h" class="section-title">Back for you</h2>
        <p class="t-small muted">You asked to see {back.length === 1 ? "this" : "these"} again. {back.length === 1 ? "It stays" : "They stay"} at the top until you open {back.length === 1 ? "it" : "them"}.</p>
        <div class="card">
          {#each back as m, i (m.id)}<ConversationRow {m} first={i === 0} {stream} />{/each}
        </div>
      </section>
    {/if}
    {#if fresh.length}
      <section aria-labelledby="new-h" class="group">
        <h2 id="new-h" class="section-title">New for you</h2>
        <div class="card">
          {#each fresh as m, i (m.id)}<ConversationRow {m} first={i === 0} {stream} />{/each}
        </div>
      </section>
    {/if}
    {#if seen.length}
      <section aria-labelledby="seen-h" class="group seen">
        <h2 id="seen-h" class="section-title">Seen</h2>
        {#each seen as m (m.id)}<ConversationRow {m} {stream} />{/each}
      </section>
    {/if}
  {/if}
</div>

<style>
  .chips { flex-wrap: wrap; gap: var(--space-2); }
  .chip {
    display: inline-flex; align-items: center; min-height: var(--control-m); padding: 0 var(--space-4);
    border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill);
    background: var(--surface); color: var(--ink-2); text-decoration: none; font-size: var(--ui-size); font-weight: var(--ui-weight);
  }
  .chip.on { background: var(--ink); border-color: var(--ink); color: var(--ground); font-weight: var(--body-strong-weight); }
  .head { display: flex; flex-direction: column; gap: var(--space-1); }
  .sub { display: flex; flex-wrap: wrap; align-items: baseline; gap: var(--space-2) var(--space-6); }
  .group { display: flex; flex-direction: column; gap: var(--space-3); }
  .seen { gap: var(--space-1); }
  .seen h2 { margin-bottom: var(--space-2); }
  .piles { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(var(--pile-min), 100%), 1fr)); gap: var(--space-4); }
  .pile { display: flex; align-items: center; gap: var(--space-4); padding: var(--space-4) var(--space-5); color: var(--ink); text-decoration: none; }
  .pile:hover { color: var(--ink); }
  .pile :global(.accent) { color: var(--accent); }
  .pile-text { display: flex; flex-direction: column; min-width: 0; flex: 1; }
  .faces { display: flex; }
  .faces :global(.avatar + .avatar) { margin-left: calc(var(--space-2) * -1); }
</style>
