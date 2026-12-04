<script lang="ts">
  import type { Action, Folder, Summary } from "../lib/api";
  import { act, barMenu, pile, selection, type PileKey } from "../lib/state.svelte";
  import DatePicker from "./DatePicker.svelte";
  import Icon from "./Icon.svelte";
  import MoveMenu from "./MoveMenu.svelte";

  // The bar over a list while conversations are ticked, in groups: the piles, then Archive and Delete,
  // then More (⋯: Mark unread, Move to, Spam), and Clear at the right. In a pile's own view the button
  // that takes the selection off it stands in that pile's place. The Archive and the trash offer
  // Restore instead. A group wraps as a whole; on a phone Clear stays on the first line.
  let { items, kind }: { items: Summary[]; kind: "stream" | "archive" | "trash" | "folder" | PileKey } = $props();
  const folderish = $derived(kind === "archive" || kind === "trash");
  const picked = $derived(items.filter((m) => selection.ids.includes(m.id)));
  const all = $derived(picked.length === items.length);
  const piles: { key: PileKey; icon: "toreply" | "keep" | "remind"; label: string; off: string }[] = [
    { key: "toreply", icon: "toreply", label: "To reply", off: "Take off To reply" },
    { key: "keep", icon: "keep", label: "Keep", off: "Take off Keep" },
    { key: "remind", icon: "remind", label: "Remind me", off: "Bring back now" },
  ];
  let busy = $state(false);
  let more = $state<HTMLDetailsElement>();
  let reminding = $state(false);
  // The keys empty the selection outside the bar too (a, d, U, t, p): the picker closes with it.
  $effect(() => {
    if (!picked.length) reminding = false;
  });

  function close() {
    if (more) more.open = false;
    barMenu.move = false;
  }

  async function put(p: PileKey, on: boolean, at?: Date) {
    if (busy || !picked.length) return;
    busy = true;
    close();
    await pile(p, picked, on, at);
    reminding = false;
    busy = false;
  }

  async function run(a: Action, f?: Folder) {
    if (busy || !picked.length) return;
    busy = true;
    close();
    reminding = false;
    await act(a, picked, f);
    busy = false;
  }
</script>

{#if picked.length}
  <div role="toolbar" aria-label={`${picked.length} selected`} class="bar card fade-in" data-testid="selection-bar">
    <label class="count t-ui">
      <input type="checkbox" class="focus" checked={all} onchange={() => (selection.ids = all ? [] : items.map((m) => m.id))} />
      <span>{picked.length} selected</span><span class="sr">. Select all</span>
    </label>
    <span class="break" aria-hidden="true"></span>
    {#if !folderish}
      <span class="sep" aria-hidden="true"></span>
      <span class="group">
        {#each piles as p (p.key)}
          {#if p.key === kind}
            <button type="button" class="btn btn-s press focus" disabled={busy} onclick={() => put(p.key, false)}><Icon name="check" />{p.off}</button>
          {:else if p.key === "remind"}
            <button type="button" class="btn btn-s press focus" aria-expanded={reminding} disabled={busy} onclick={() => (reminding = !reminding)}><Icon name="remind" />Remind me</button>
          {:else}
            <button type="button" class="btn btn-s press focus" disabled={busy} onclick={() => put(p.key, true)}><Icon name={p.icon} />{p.label}</button>
          {/if}
        {/each}
      </span>
    {/if}
    <span class="sep" aria-hidden="true"></span>
    <span class="group">
      {#if folderish}
        <button type="button" class="btn btn-s press focus" disabled={busy} onclick={() => run("restore")}><Icon name="restore" />Restore</button>
        {#if kind === "archive"}<button type="button" class="btn btn-s press focus" disabled={busy} onclick={() => run("delete")}><Icon name="trash" />Delete</button>{/if}
      {:else}
        <button type="button" class="btn btn-s press focus" disabled={busy} onclick={() => run("archive")}><Icon name="archive" />Archive</button>
        <button type="button" class="btn btn-s press focus" disabled={busy} onclick={() => run("delete")}><Icon name="trash" />Delete</button>
      {/if}
    </span>
    {#if kind !== "trash"}
      <!-- Restore is how mail leaves the trash; a move skips messages there. -->
      <span class="sep" aria-hidden="true"></span>
      <details class="menu-anchor group" bind:this={more} ontoggle={() => !more?.open && (barMenu.move = false)}>
        <summary class="btn btn-s icon-btn press focus" aria-label="More actions" title="More"><Icon name="more" class="icon-m" /></summary>
        {#if barMenu.move}
          <MoveMenu start onpick={(f) => run("move", f)} />
        {:else}
          <div class="menu card menu-start" role="menu" aria-label="More actions">
            {#if !folderish}<button type="button" role="menuitem" class="menu-item row-hover focus" disabled={busy} onclick={() => run("unread")}><Icon name="unread" />Mark unread</button>{/if}
            <button type="button" role="menuitem" class="menu-item row-hover focus" onclick={(e) => { e.preventDefault(); barMenu.move = true; }}><Icon name="folder" />Move to…</button>
            {#if !folderish}<button type="button" role="menuitem" class="menu-item row-hover focus" disabled={busy} onclick={() => run("spam")}><Icon name="spam" />Spam</button>{/if}
          </div>
        {/if}
      </details>
    {/if}
    <button type="button" class="btn btn-ghost btn-s press focus clear" onclick={() => ((selection.ids = []), (reminding = false))}><Icon name="close" />Clear</button>
    <!-- Remind me opens under the bar at its right edge, so it fits a phone too. -->
    {#if reminding}<div class="remind"><DatePicker {busy} onpick={(at) => put("remind", true, at)} oncancel={() => (reminding = false)} /></div>{/if}
  </div>
{/if}

<style>
  .bar {
    position: relative; display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2);
    padding: var(--space-2); box-shadow: var(--shadow-raised);
  }
  .count { display: inline-flex; align-items: center; gap: var(--space-3); min-height: var(--control-l); padding: 0 0 0 var(--space-2); font-weight: var(--body-strong-weight); cursor: pointer; }
  .count input { width: var(--icon-s); height: var(--icon-s); margin: 0; accent-color: var(--accent); cursor: pointer; }
  /* Each group stays whole: when the bar is too narrow, the group moves to the next line. */
  .group { display: inline-flex; flex-wrap: nowrap; align-items: center; gap: var(--space-1); }
  .sep { width: var(--hairline); height: var(--control-m); background: var(--border); }
  .clear { margin-left: auto; }
  .icon-btn { width: var(--control-s); padding: 0; }
  .break { display: none; }
  .remind { position: absolute; top: calc(100% + var(--space-2)); right: 0; max-width: 100%; z-index: 4; }
  /* A phone puts Clear at the right of the first line: see design/layout.css. */
</style>
