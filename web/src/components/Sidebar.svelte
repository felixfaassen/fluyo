<script lang="ts">
  import { flushSync } from "svelte";
  import type { Stream } from "../lib/api";
  import { folders, go, lists, replace, route, session } from "../lib/state.svelte";
  import Avatar from "./Avatar.svelte";
  import Icon from "./Icon.svelte";
  import NavItem from "./NavItem.svelte";

  // active is a stream, archive, trash or the id of an open folder.
  let { active, onlogout }: { active: string; onlogout: () => void } = $props();
  const made = $derived(folders.items.filter((f) => !f.role));

  const count = (s: Stream) => lists[s].items.length;
  const unread = $derived(lists.inbox.items.filter((m) => m.unread).length);

  // The search field opens the results page with what was typed; / focuses it from every page.
  // The first key already opens it: the page's field takes over the text and the caret, and the
  // results follow the typing there (row 13 of the canvas).
  let q = $state("");
  function typing(e: Event) {
    // Mid-composition (a dead key, an IME) the text is not final: compositionend hands it over.
    if ((e as InputEvent).isComposing || !q.trim()) return;
    const at = (e.currentTarget as HTMLInputElement).selectionStart ?? q.length;
    // One history entry for a search: Back returns to the page the person came from.
    (route.path === "/search" ? replace : go)(`/search?q=${encodeURIComponent(q)}`);
    q = "";
    flushSync();
    const field = document.getElementById("search-q") as HTMLInputElement | null;
    field?.focus();
    field?.setSelectionRange(at, at);
  }
  function search(e: SubmitEvent) {
    e.preventDefault();
    go(`/search${q.trim() ? `?q=${encodeURIComponent(q.trim())}` : ""}`);
    q = "";
    (document.activeElement as HTMLElement | null)?.blur();
  }
</script>

<nav aria-label="Mail" class="sidebar">
  <span class="wordmark t-wordmark"><Icon name="wave" class="icon-l" />fluyo</span>

  <form role="search" class="search focus-within" onsubmit={search}>
    <Icon name="search" />
    <input bind:value={q} oninput={typing} oncompositionend={typing} type="search" id="search-side" aria-label="Search all mail" aria-keyshortcuts="/" placeholder="Search" autocomplete="off" enterkeyhint="search" />
    <kbd class="key t-caption" aria-hidden="true">/</kbd>
  </form>

  <div class="group">
    <span class="section-title label">Streams</span>
    <div class="items">
      <NavItem href="/" icon="inbox" label="Inbox" current={active === "inbox"} count={unread} />
      <NavItem href="/stream/updates" icon="updates" label="Updates" current={active === "updates"} />
      <NavItem href="/stream/receipts" icon="receipts" label="Receipts" current={active === "receipts"} />
      <NavItem href="/stream/newsenders" icon="newsenders" label="New senders" current={active === "newsenders"} count={count("newsenders")} badge />
    </div>
  </div>

  <div class="group">
    <span class="section-title label">Piles</span>
    <div class="items">
      <NavItem href="/stream/toreply" icon="toreply" label="To reply" current={active === "toreply"} count={count("toreply")} />
      <NavItem href="/stream/keep" icon="keep" label="Keep" current={active === "keep"} count={count("keep")} />
      <NavItem href="/stream/remind" icon="remind" label="Remind me" current={active === "remind"} count={count("remind")} />
    </div>
  </div>

  <div class="group">
    <span class="section-title label">Find</span>
    <div class="items">
      <NavItem href="/stream/archive" icon="archive" label="Archive" current={active === "archive"} />
      <NavItem href="/stream/trash" icon="trash" label="Trash" current={active === "trash"} />
    </div>
  </div>

  {#if made.length}
    <div class="group">
      <span class="section-title label">Folders</span>
      <div class="items">
        {#each made as f (f.id)}<NavItem href={`/folder/${encodeURIComponent(f.id)}`} icon="folder" label={f.name} current={active === f.id} />{/each}
      </div>
    </div>
  {/if}

  <div class="me">
    <Avatar person={session.user} size="m" self />
    <span class="who t-ui ellipsis">{session.user}</span>
    <button type="button" class="btn btn-ghost btn-s press focus" onclick={onlogout}>Sign out</button>
  </div>
</nav>

<style>
  .sidebar {
    position: sticky; top: 0; min-height: 100vh;
    display: flex; flex-direction: column; gap: var(--space-7);
    padding: var(--space-7) var(--space-5);
    background: var(--ground-sidebar);
  }
  .wordmark { display: flex; align-items: center; gap: var(--space-2); padding: 0 var(--space-3); }
  .wordmark :global(svg) { color: var(--accent); }
  .search {
    display: flex; align-items: center; gap: var(--space-2); min-height: var(--control-l); margin-top: calc(var(--space-3) * -1); padding: 0 var(--space-2) 0 var(--space-3);
    border: var(--hairline) solid transparent; border-radius: var(--radius-input); background: var(--surface); color: var(--ink-2);
  }
  .search input { flex: 1 1 auto; min-width: 0; min-height: var(--control-s); border: 0; background: transparent; color: var(--ink); font: inherit; font-size: var(--small-size); outline: none; }
  .search input::-webkit-search-cancel-button { display: none; }
  .group { display: flex; flex-direction: column; gap: var(--space-2); }
  .label { padding: 0 var(--space-3); }
  .items { display: flex; flex-direction: column; gap: var(--hairline); }
  .me { margin-top: auto; display: flex; align-items: center; gap: var(--space-3); padding: var(--space-1); }
  .who { flex: 1; min-width: 0; }
</style>
