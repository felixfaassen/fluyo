<script lang="ts">
  import type { Action, Folder, Summary } from "../lib/api";
  import { act, pile, selection, type PileKey } from "../lib/state.svelte";
  import DatePicker from "./DatePicker.svelte";
  import Icon, { type IconName } from "./Icon.svelte";
  import MoveMenu from "./MoveMenu.svelte";

  // The bar over a list while conversations are ticked: what to do with all of them at once.
  // The Archive and the trash offer Restore; the streams, folders and piles the rest, the piles first.
  // In a pile's own view the first button takes the selection off that pile.
  let { items, kind }: { items: Summary[]; kind: "stream" | "archive" | "trash" | "folder" | PileKey } = $props();
  const piled = $derived(kind === "toreply" || kind === "keep" || kind === "remind");
  const offLabel = { toreply: "Take off To reply", keep: "Take off Keep", remind: "Bring back now" };
  const picked = $derived(items.filter((m) => selection.ids.includes(m.id)));
  const all = $derived(picked.length === items.length);
  const buttons: { action: Action; icon: IconName; label: string }[] = $derived(
    kind === "archive" || kind === "trash"
      ? [{ action: "restore", icon: "restore", label: "Restore" }, ...(kind === "archive" ? [{ action: "delete" as const, icon: "trash" as const, label: "Delete" }] : [])]
      : [
          { action: "archive", icon: "archive", label: "Archive" },
          { action: "delete", icon: "trash", label: "Delete" },
        ],
  );
  let busy = $state(false);
  let move = $state<HTMLDetailsElement>();
  let reminding = $state(false);
  // The keys empty the selection outside the bar too (a, d, U, t, p): the picker closes with it.
  $effect(() => {
    if (!picked.length) reminding = false;
  });

  async function put(p: PileKey, on: boolean, at?: Date) {
    if (busy || !picked.length) return;
    busy = true;
    if (move) move.open = false;
    await pile(p, picked, on, at);
    reminding = false;
    busy = false;
  }

  async function run(a: Action, f?: Folder) {
    if (busy || !picked.length) return;
    busy = true;
    if (move) move.open = false;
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
    <span class="sep" aria-hidden="true"></span>
    {#if kind === "toreply" || kind === "keep" || kind === "remind"}
      {@const k = kind}
      <button type="button" class="btn btn-s press focus" disabled={busy} onclick={() => put(k, false)}><Icon name="check" />{offLabel[k]}</button>
    {/if}
    {#each buttons as b (b.action)}
      <button type="button" class="btn btn-s press focus" disabled={busy} onclick={() => run(b.action)}><Icon name={b.icon} />{b.label}</button>
    {/each}
    {#if kind === "stream" || kind === "folder" || piled}
      {#if kind !== "toreply"}<button type="button" class="btn btn-s press focus" disabled={busy} onclick={() => put("toreply", true)}><Icon name="toreply" />To reply</button>{/if}
      {#if kind !== "keep"}<button type="button" class="btn btn-s press focus" disabled={busy} onclick={() => put("keep", true)}><Icon name="keep" />Keep</button>{/if}
      <button type="button" class="btn btn-s press focus" aria-expanded={reminding} disabled={busy} onclick={() => (reminding = !reminding)}><Icon name="remind" />Remind me</button>
      <span class="sep" aria-hidden="true"></span>
      <button type="button" class="btn btn-s press focus" disabled={busy} onclick={() => run("unread")}><Icon name="unread" />Mark unread</button>
    {/if}
    {#if kind !== "trash"}
      <!-- Restore is how mail leaves the trash; a move skips messages there. -->
      <details class="menu-anchor" bind:this={move}>
        <summary class="btn btn-s press focus"><Icon name="folder" />Move to</summary>
        <MoveMenu start onpick={(f) => run("move", f)} />
      </details>
    {/if}
    {#if kind !== "archive" && kind !== "trash"}
      <button type="button" class="btn btn-s press focus" disabled={busy} onclick={() => run("spam")}><Icon name="spam" />Spam</button>
    {/if}
    <button type="button" class="btn btn-ghost btn-s press focus clear" onclick={() => ((selection.ids = []), (reminding = false))}><Icon name="close" />Clear</button>
    <!-- Remind me opens under the bar at its right edge, so it fits a phone too. -->
    {#if reminding}<div class="remind"><DatePicker {busy} onpick={(at) => put("remind", true, at)} oncancel={() => (reminding = false)} /></div>{/if}
  </div>
{/if}

<style>
  .bar {
    position: relative; display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2);
    padding: var(--space-2) var(--space-3) var(--space-2) var(--space-2); box-shadow: var(--shadow-raised);
  }
  .count { display: inline-flex; align-items: center; gap: var(--space-3); min-height: var(--control-l); padding: 0 var(--space-3); font-weight: var(--body-strong-weight); cursor: pointer; }
  .count input { width: var(--icon-s); height: var(--icon-s); margin: 0; accent-color: var(--accent); cursor: pointer; }
  .sep { width: var(--hairline); align-self: stretch; margin: var(--space-2) 0; background: var(--border); }
  .clear { margin-left: auto; }
  .remind { position: absolute; top: calc(100% + var(--space-2)); right: 0; max-width: 100%; z-index: 4; }
</style>
