<script lang="ts">
  import { untrack } from "svelte";
  import type { ApiError } from "../lib/api";
  import { drive, keepText, personName, savedAt, savedShort, size, versionHref, type FileVersion, type Item, type Retention } from "../lib/drive";
  import { longDate } from "../lib/format";
  import { announce, session } from "../lib/state.svelte";
  import Avatar from "./Avatar.svelte";
  import ConfirmDialog from "./ConfirmDialog.svelte";
  import Icon from "./Icon.svelte";

  // Drive canvas row 2: the versions of a file beside the list, newest first, with who saved each and
  // when, Download, and Restore, which makes the version the newest and keeps every other. A file a
  // program holds locked, or a folder you may only read, keeps Download and explains why Restore is gone.
  let { item, path, folder, canWrite, onclose, onrestored }: {
    item: Item; path: string; folder: string; canWrite: boolean; onclose: () => void; onrestored: () => void;
  } = $props();

  let versions = $state<FileVersion[] | null>(null);
  let keep = $state<Retention | null>(null);
  let error = $state<ApiError | null>(null);
  let all = $state(false);
  let asking = $state<FileVersion | null>(null);
  let busy = $state(false);
  // A restore made here names the version it came from, for its tag.
  let restoredFrom = $state<Record<string, string>>({});

  let ctl: AbortController | null = null;
  async function load() {
    ctl?.abort();
    const c = (ctl = new AbortController());
    error = null;
    try {
      const r = await drive.versions(path, c.signal);
      if (c.signal.aborted) return;
      [versions, keep] = [[...r.items].reverse(), r.keep];
    } catch (e) {
      if (!c.signal.aborted) error = e as ApiError;
    }
  }
  $effect(() => {
    void path;
    untrack(() => {
      [versions, all, asking, restoredFrom] = [null, false, null, {}];
      void load();
    });
    return () => ctl?.abort();
  });
  // On a phone the panel opens below the list, out of sight: bring it into view for each file.
  let panelEl = $state<HTMLElement>();
  $effect(() => {
    void path;
    panelEl?.scrollIntoView({ block: "nearest" });
  });

  const first = 6;
  const shown = $derived(versions ? (all ? versions : versions.slice(0, first)) : []);
  const older = $derived(versions ? versions.length - shown.length : 0);
  const mayRestore = $derived(canWrite && !item.lockedBy);
  const self = (by?: string) => !!by && by.toLowerCase() === session.user.toLowerCase();
  const clock = (iso: string) => new Date(iso).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" });

  async function restore() {
    if (!asking) return;
    const v = asking;
    busy = true;
    try {
      // A file deleted since this panel opened comes back with the version.
      const listing = await drive.list(path.slice(0, path.lastIndexOf("/")) || "/").catch(() => null);
      const gone = !!listing && !listing.items.some((i) => i.name === item.name && !i.dir);
      const n = await drive.restore(path, v.id);
      restoredFrom = { ...restoredFrom, [n.id]: v.time };
      announce(gone ? `Brought back ${item.name} with the version of ${savedShort(v.time)}.` : `Restored the version of ${savedShort(v.time)}.`);
      onrestored();
      await load();
    } catch (e) {
      const err = e as ApiError;
      announce(
        err.status === 423 ? `${item.name} is open in a program on someone's computer. Restore it once it is closed.`
        : err.status === 403 ? `You can't change things in ${folder}.`
        : err.status === 404 ? `${item.name} could not come back: the folder it was in is gone. Make the folder again, then restore.`
        : err.message,
      );
    } finally {
      busy = false;
      asking = null;
    }
  }
  const current = $derived(versions?.[0]);
  const askText = $derived.by(() => {
    if (!asking) return "";
    const today = current && savedAt(current.time).startsWith("Today");
    return `The version of ${longDate(new Date(asking.time))}, ${clock(asking.time)} becomes the newest version of ${item.name}. ${today ? "Today’s" : "The current"} version stays in the list, so nothing is lost.`;
  });
</script>

<aside bind:this={panelEl} aria-labelledby="vr-h" class="panel card" data-testid="drive-versions">
  <div class="head">
    <span class="title"><span class="label t-small">Versions</span><h2 id="vr-h" class="name">{item.name}</h2></span>
    <button type="button" class="icon-btn press focus" aria-label="Close the versions" onclick={onclose}><Icon name="close" /></button>
  </div>

  <p class="muted t-small">Every save keeps a version, also from Word and mounted drives.{keep ? ` ${keepText(keep)}` : ""}</p>

  {#if item.lockedBy}
    <div role="status" class="note lock" data-testid="versions-locked">
      <Icon name="lock" />
      {#if self(item.lockedBy)}
        <span class="t-small"><strong>You have it open in a program</strong> You can download a version now. Close the file, then restore one.</span>
      {:else}
        <span class="t-small"><strong>{personName(item.lockedBy)} has it open</strong> You can download a version now. Restore one once {personName(item.lockedBy)} has closed the file, so neither of you loses work.</span>
      {/if}
    </div>
  {:else if !canWrite}
    <p class="note hint t-small" data-testid="versions-read-only"><Icon name="lock" />You may read {folder} but not change it, so you can download a version but not restore one.</p>
  {/if}

  {#if error}
    <p class="muted t-small">The versions did not load. {error.message} <button type="button" class="btn btn-s press focus" onclick={load}>Try again</button></p>
  {:else if !versions}
    <p class="muted t-small">Loading the versions…</p>
  {:else if !versions.length}
    <p class="muted t-small">No versions of {item.name} yet. The next save keeps one.</p>
  {:else}
    <ol class="list">
      {#each shown as v, i (v.id)}
        {@const from = restoredFrom[v.id]}
        <li class="row" class:on={asking?.id === v.id} data-testid="version">
          <Avatar person={v.by ? personName(v.by) : "?"} size="m" self={self(v.by)} />
          <span class="text">
            <span class="when t-ui">{savedAt(v.time)}{#if i === 0}<span class="chip t-caption">{from ? `Current · restored from ${savedShort(from)}` : "Current"}</span>{/if}</span>
            <span class="muted t-small">{v.by ? `${personName(v.by)} · ` : ""}<span class="nowrap">{size(v.size)}</span></span>
          </span>
          {#if i > 0}
            <span class="acts">
              <a href={versionHref(path, v.id)} download={item.name} class="icon-btn press focus" aria-label={`Download the version of ${savedAt(v.time)}`}><Icon name="download" /></a>
              {#if mayRestore}<button type="button" class="btn btn-s press focus" onclick={() => (asking = v)} aria-label={`Restore the version of ${savedAt(v.time)}`}>Restore</button>{/if}
            </span>
          {/if}
        </li>
      {/each}
    </ol>
    {#if older > 0}
      <button type="button" class="btn btn-s press focus more" onclick={() => (all = true)}>Show {older} older version{older === 1 ? "" : "s"}</button>
    {/if}
  {/if}
</aside>

{#if asking}
  {@const v = asking}
  <ConfirmDialog title="Restore this version?" text={askText} confirm="Restore" icon="restore" {busy} onconfirm={restore} oncancel={() => (asking = null)}>
    <div class="picked" data-testid="restore-version">
      <Avatar person={v.by ? personName(v.by) : "?"} size="m" self={self(v.by)} />
      <span class="text"><span class="t-ui">{savedAt(v.time)}</span><span class="muted t-small">{v.by ? `${personName(v.by)} · ` : ""}{size(v.size)}</span></span>
    </div>
  </ConfirmDialog>
{/if}

<style>
  .panel { flex: 1 1 var(--picker-width); min-width: 0; max-width: var(--header-text-basis); display: flex; flex-direction: column; gap: var(--space-4); padding: var(--space-6); }
  .head { display: flex; align-items: flex-start; gap: var(--space-3); }
  .title { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: var(--space-1); }
  .label { font-weight: var(--ui-weight); color: var(--label); }
  .name { margin: 0; font-size: var(--ui-size); font-weight: var(--body-strong-weight); overflow-wrap: anywhere; }
  .icon-btn { width: var(--control-m); height: var(--control-m); flex: none; padding: 0; display: flex; align-items: center; justify-content: center; border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: var(--ink-2); cursor: pointer; }
  .note { margin: 0; display: flex; gap: var(--space-3); padding: var(--space-3) var(--space-4); border-radius: var(--radius-input); }
  .note.lock { background: var(--status-remind-bg); color: var(--status-remind-fg); }
  .note.lock strong { display: block; font-weight: var(--body-strong-weight); }
  .note.hint { background: var(--hint); border: var(--hairline) solid var(--hint-border); color: var(--ink-2); }
  .list { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; }
  .row { display: flex; align-items: center; gap: var(--space-3); padding: var(--space-3) 0; border-top: var(--hairline) solid var(--divider); }
  .row.on { background: var(--surface-focus); }
  .text { flex: 1; min-width: 0; display: flex; flex-direction: column; }
  .when { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .chip { display: inline-flex; align-items: center; min-height: var(--badge); padding: 0 var(--space-2); border-radius: var(--radius-pill); background: var(--accent-tint); color: var(--accent-ink); font-weight: var(--ui-weight); }
  .acts { display: flex; align-items: center; gap: var(--space-1); }
  .acts a { text-decoration: none; }
  .nowrap { white-space: nowrap; }
  .more { align-self: flex-start; }
  .picked { display: flex; align-items: center; gap: var(--space-3); padding: var(--space-3) var(--space-4); border-radius: var(--radius-input); background: var(--ground); border: var(--hairline) solid var(--border); }
  p { margin: 0; }
</style>
