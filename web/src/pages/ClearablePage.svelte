<script lang="ts">
  import AllKeys from "../components/AllKeys.svelte";
  import Icon from "../components/Icon.svelte";
  import InlineHint from "../components/InlineHint.svelte";
  import ConversationRow from "../components/ConversationRow.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { api } from "../lib/api";
  import { announce, go, handle, lists, load, nameOf, route } from "../lib/state.svelte";
  import MagazineView from "./MagazineView.svelte";
  import { byMonth, clearedText, counts } from "../lib/triage";

  // Updates and Receipts, row 4 of the Mail canvas: the stream with its counts and Clear all, which Undo reverses.
  let { stream }: { stream: "updates" | "receipts" } = $props();
  const list = $derived(lists[stream]);
  const name = $derived(nameOf(stream));
  const now = new Date();
  // Updates also reads as a magazine of stories: /stream/updates?view=reading.
  const reading = $derived(stream === "updates" && new URLSearchParams(route.search).get("view") === "reading");
  // A new reading column after Clear all and its undo.
  let column = $state(0);
  function view(e: MouseEvent, href: string) {
    e.preventDefault();
    go(href);
  }
  const copy = {
    updates: {
      intro: "Newsletters and updates, out of your Inbox. Read them when you have a moment.",
      hint: "Mail from senders you sent to Updates collects here. Skim it, then clear it all at once. Cleared updates stay in search.",
      empty: "New updates collect here until you have time for them.",
    },
    receipts: {
      intro: "Receipts, invoices and notifications, kept out of the way.",
      hint: "Receipts and notifications land here, so your Inbox stays for people. Search finds every one of them later.",
      empty: "New receipts collect here. Search still finds every one you cleared.",
    },
  };
  const unread = $derived(list.items.filter((m) => m.unread));
  // The calm header (Mail canvas row 16): one subtitle, then one toolbar.
  const subtitle = $derived(
    reading ? (unread.length ? `What your newsletters wrote, story by story. ${unread.length} unread.` : "Nothing unread. Stories from your newsletters show here.")
    : stream === "updates" && list.items.length ? `Newest first. ${unread.length ? `${unread.length} unread of ${list.items.length}.` : `${list.items.length} in all, all read.`}`
    : `${copy[stream].intro}${list.items.length ? " " + counts(list.items) : ""}`,
  );
  const read = $derived(list.items.filter((m) => !m.unread));
  const sections = $derived(
    stream === "updates"
      ? [{ label: "Unread", items: unread, card: true }, { label: "Read", items: read, card: false }].filter((s) => s.items.length)
      : byMonth(list.items, now).map((s) => ({ ...s, card: false })),
  );

  let clearing = $state(false);
  let cleared = $state(false);
  $effect(() => {
    void stream;
    cleared = false;
  });

  async function clear() {
    if (clearing) return;
    clearing = true;
    const s = stream;
    try {
      const ids = await api.clear(s);
      lists[s].items = [];
      cleared = true;
      column++;
      announce(clearedText(ids.length, s), () => restore(s, ids));
    } catch (err) {
      const e = handle(err);
      announce(`Fluyo could not clear ${nameOf(s)}. Try again in a moment.${e.requestId ? ` Request id ${e.requestId}.` : ""}`);
      await load(s);
    } finally {
      clearing = false;
    }
  }

  async function restore(s: "updates" | "receipts", ids: string[]) {
    try {
      const { ids: skipped } = await api.restore(s, ids);
      announce(skipped.length ? `${ids.length - skipped.length} back in ${nameOf(s)}. ${skipped.length} had moved elsewhere.` : `Back in ${nameOf(s)}.`);
    } catch (err) {
      handle(err);
      announce(`Fluyo could not bring ${nameOf(s)} back. Try again in a moment.`);
    }
    cleared = false;
    await load(s);
    column++;
  }
</script>

<div class="column">
  <header class="head calm">
    <div class="title">
      <h1 class="t-display-xl page-title">{name}</h1>
      <p class="muted">{subtitle}</p>
    </div>
    <div class="tools">
      {#if stream === "updates"}
        <div role="group" aria-label="View" class="toggle">
          <a href="/stream/updates" onclick={(e) => view(e, "/stream/updates")} aria-current={reading ? undefined : "page"} class="press focus" class:on={!reading} data-back={reading ? "" : undefined}><Icon name="list" />List</a>
          <a href="/stream/updates?view=reading" onclick={(e) => view(e, "/stream/updates?view=reading")} aria-current={reading ? "page" : undefined} class="press focus" class:on={reading}><Icon name="book" />Reading view</a>
        </div>
      {/if}
      <AllKeys />
      {#if list.items.length}<span class="rule desktop-only" aria-hidden="true"></span>{/if}
    </div>
    {#if list.items.length}
      <button type="button" class="btn btn-l press focus clear" disabled={clearing} onclick={clear}><Icon name="check" />{clearing ? "Clearing" : "Clear all"}</button>
    {/if}
  </header>

  {#if reading}
    {#key column}<MagazineView />{/key}
  {:else if list.error}
    <States title={`${name} did not load`} text="Fluyo could not reach the mail server. Your mail is safe. Try again in a moment." error={list.error} onretry={() => load(stream)} action="Back to Inbox" href="/" />
  {:else if list.loading && !list.items.length}
    <section aria-busy="true" class="group">
      <h2 class="section-title">{name}</h2>
      <Skeleton label={`Loading ${name}`} />
    </section>
  {:else if !list.items.length}
    <States title={cleared ? `${name} are clear` : `Nothing in ${name}`} art="letter" text={copy[stream].empty} action="Back to Inbox" href="/" />
  {:else}
    <InlineHint title={name} text={copy[stream].hint} />
    {#each sections as s (s.label)}
      <section aria-label={s.label} class="group">
        <h2 class="section-title">{s.label}</h2>
        {#if s.card}
          <div class="card">{#each s.items as m, i (m.id)}<ConversationRow {m} first={i === 0} />{/each}</div>
        {:else}
          <div class="rows">{#each s.items as m (m.id)}<ConversationRow {m} />{/each}</div>
        {/if}
      </section>
    {/each}
  {/if}
</div>

<style>
  .head {
    display: grid; grid-template-columns: minmax(0, 1fr) auto; grid-template-areas: "title title" "tools clear";
    align-items: center; gap: var(--space-4) var(--space-4); padding-bottom: var(--space-5); border-bottom: var(--hairline) solid var(--divider);
  }
  .title { grid-area: title; display: flex; flex-direction: column; gap: var(--space-1); min-width: 0; }
  .title p { margin: 0; }
  .tools { grid-area: tools; display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-4); min-width: 0; }
  .rule { align-self: stretch; border-left: var(--hairline) solid var(--divider); }
  .clear { grid-area: clear; }
  .toggle { display: inline-flex; gap: calc(var(--space-1) / 2); padding: calc(var(--space-1) - var(--hairline)); border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); background: var(--surface); }
  .toggle a {
    display: inline-flex; align-items: center; gap: var(--space-2); min-height: var(--control-s); padding: 0 var(--space-4);
    border-radius: var(--radius-pill); color: var(--ink-2); text-decoration: none; font-size: var(--small-size); font-weight: var(--ui-weight);
  }
  .toggle a.on { background: var(--ink); color: var(--ground); font-weight: var(--body-strong-weight); }
  .group { display: flex; flex-direction: column; gap: var(--space-3); }
  .rows { display: flex; flex-direction: column; gap: var(--space-1); }
</style>
