<script lang="ts">
  import type { Action, Folder, Summary } from "../lib/api";
  import { act, selection } from "../lib/state.svelte";
  import Icon, { type IconName } from "./Icon.svelte";
  import MoveMenu from "./MoveMenu.svelte";

  // The bar over a list while conversations are ticked: what to do with all of them at once.
  // The Archive and the trash offer Restore; the streams and folders the rest.
  let { items, kind }: { items: Summary[]; kind: "stream" | "archive" | "trash" | "folder" } = $props();
  const picked = $derived(items.filter((m) => selection.ids.includes(m.id)));
  const all = $derived(picked.length === items.length);
  const buttons: { action: Action; icon: IconName; label: string }[] = $derived(
    kind === "archive" || kind === "trash"
      ? [{ action: "restore", icon: "restore", label: "Restore" }, ...(kind === "archive" ? [{ action: "delete" as const, icon: "trash" as const, label: "Delete" }] : [])]
      : [
          { action: "archive", icon: "archive", label: "Archive" },
          { action: "delete", icon: "trash", label: "Delete" },
          { action: "unread", icon: "unread", label: "Mark unread" },
        ],
  );
  let busy = $state(false);
  let move = $state<HTMLDetailsElement>();

  async function run(a: Action, f?: Folder) {
    if (busy || !picked.length) return;
    busy = true;
    if (move) move.open = false;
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
    {#each buttons as b (b.action)}
      <button type="button" class="btn btn-s press focus" disabled={busy} onclick={() => run(b.action)}><Icon name={b.icon} />{b.label}</button>
    {/each}
    {#if kind !== "trash"}
      <!-- Restore is how mail leaves the trash; a move skips messages there. -->
      <details class="menu-anchor" bind:this={move}>
        <summary class="btn btn-s press focus"><Icon name="folder" />Move to</summary>
        <MoveMenu start onpick={(f) => run("move", f)} />
      </details>
    {/if}
    {#if kind === "stream" || kind === "folder"}
      <button type="button" class="btn btn-s press focus" disabled={busy} onclick={() => run("spam")}><Icon name="spam" />Spam</button>
    {/if}
    <button type="button" class="btn btn-ghost btn-s press focus clear" onclick={() => (selection.ids = [])}><Icon name="close" />Clear</button>
  </div>
{/if}

<style>
  .bar {
    display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2);
    padding: var(--space-2) var(--space-3) var(--space-2) var(--space-2); box-shadow: var(--shadow-raised);
  }
  .count { display: inline-flex; align-items: center; gap: var(--space-3); min-height: var(--control-l); padding: 0 var(--space-3); font-weight: var(--body-strong-weight); cursor: pointer; }
  .count input { width: var(--icon-s); height: var(--icon-s); margin: 0; accent-color: var(--accent); cursor: pointer; }
  .sep { width: var(--hairline); align-self: stretch; margin: var(--space-2) 0; background: var(--border); }
  .clear { margin-left: auto; }
</style>
