<script lang="ts">
  import AllKeys from "../components/AllKeys.svelte";
  import Icon from "../components/Icon.svelte";
  import InlineHint from "../components/InlineHint.svelte";
  import ConversationRow from "../components/ConversationRow.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { api } from "../lib/api";
  import { announce, handle, lists, load, nameOf } from "../lib/state.svelte";
  import { byMonth, clearedText, counts } from "../lib/triage";

  // Updates and Receipts, row 4 of the canvas: the stream with its counts and Clear all, which Undo reverses.
  let { stream }: { stream: "updates" | "receipts" } = $props();
  const list = $derived(lists[stream]);
  const name = $derived(nameOf(stream));
  const now = new Date();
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
  }
</script>

<div class="column">
  <header class="head">
    <div class="title">
      <h1 class="t-display-xl page-title">{name}</h1>
      <p class="muted">{copy[stream].intro}{#if list.items.length}<span class="ink-2">{" " + counts(list.items)}</span>{/if}</p>
      <AllKeys />
    </div>
    {#if list.items.length}
      <button type="button" class="btn btn-l press focus" disabled={clearing} onclick={clear}><Icon name="check" />{clearing ? "Clearing" : "Clear all"}</button>
    {/if}
  </header>

  {#if list.error}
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
  .head { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: var(--space-4) var(--space-6); }
  .title { display: flex; flex-direction: column; gap: var(--space-1); flex: 1 1 var(--header-text-basis); min-width: 0; }
  .ink-2 { color: var(--ink-2); }
  .group { display: flex; flex-direction: column; gap: var(--space-3); }
  .rows { display: flex; flex-direction: column; gap: var(--space-1); }
</style>
