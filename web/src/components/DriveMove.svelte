<script lang="ts">
  import { modal } from "../lib/modal";
  import { untrack } from "svelte";
  import { ApiError } from "../lib/api";
  import { drive, join, moveNotice, People, segments, sorted, type Access } from "../lib/drive";
  import Icon from "./Icon.svelte";

  // Drive canvas row 1, Move: pick a folder in the tree, and see who gains or loses access before the
  // items go. Escape and the scrim cancel.
  let { names, from, access, own, label, onmove, oncancel }: {
    names: string[]; from: string; access: Access; own: string; label: (path: string) => string;
    onmove: (to: string) => void; oncancel: () => void;
  } = $props();

  interface Node { path: string; depth: number; open: boolean; loaded: boolean; children: string[] }
  let nodes = $state<Record<string, Node>>({});
  let tops = $state<string[]>([]);
  let error = $state("");
  let picked = $state("");
  let accesses = $state<Record<string, Access>>({});

  const moving = $derived(names.map((n) => join(from, n)));
  const blocked = (p: string) => p === from || moving.some((m) => p === m || p.startsWith(m + "/"));

  async function load(path: string): Promise<string[]> {
    const l = await drive.list(path);
    accesses[path] = l.access;
    return sorted(l.items).filter((i) => i.dir && !(path === "/" && i.name === People)).map((i) => join(path, i.name));
  }
  $effect(() => {
    untrack(() => {
      load("/").then((ps) => {
        tops = [own, ...ps];
        for (const p of tops) nodes[p] = { path: p, depth: 0, open: false, loaded: false, children: [] };
      }, (e: ApiError) => (error = e.message));
    });
  });

  async function toggle(n: Node) {
    if (n.open) return void (n.open = false);
    if (!n.loaded) {
      try {
        n.children = await load(n.path);
      } catch (e) {
        error = (e as ApiError).message;
        return;
      }
      for (const c of n.children) nodes[c] ??= { path: c, depth: n.depth + 1, open: false, loaded: false, children: [] };
      n.loaded = true;
    }
    n.open = true;
  }
  async function pick(p: string) {
    if (blocked(p)) return;
    picked = p;
    if (!accesses[p]) {
      try {
        accesses[p] = (await drive.list(p)).access;
      } catch (e) {
        error = (e as ApiError).message;
      }
    }
  }

  // The tree as rows, each open folder's children under it.
  const rows = $derived.by(() => {
    const out: Node[] = [];
    const walk = (ps: string[]) => {
      for (const p of ps) {
        const n = nodes[p];
        if (!n) continue;
        out.push(n);
        if (n.open) walk(n.children);
      }
    };
    walk(tops);
    return out;
  });
  const to = $derived(picked ? accesses[picked] : undefined);
  const notice = $derived(to ? moveNotice(access, to, label(picked).split(" › ")[0]) : null);
  const what = $derived(names.length === 1 ? names[0] : `${names.length} items`);
  const nameOf = (p: string) => (p === own ? "Your folder" : segments(p).at(-1) ?? "");
</script>

<svelte:window onkeydown={(e) => e.key === "Escape" && oncancel()} />

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="scrim" onclick={(e) => e.target === e.currentTarget && oncancel()}>
  <div role="dialog" aria-modal="true" use:modal aria-labelledby="mv-h" class="dialog card pop-in" data-testid="move-dialog">
    <div class="intro">
      <h2 id="mv-h" class="t-display-m">Move {what}</h2>
      <p class="ink-2 t-small">{names.length > 1 ? `${names.join(", ")}. ` : ""}Pick where {names.length === 1 ? "it goes" : "they go"}.</p>
    </div>
    {#if error}<p class="error t-small" role="alert">{error}</p>{/if}
    <div role="tree" aria-label="Folders" class="tree">
      {#each rows as n (n.path)}
        {@const off = blocked(n.path)}
        <div role="treeitem" aria-selected={picked === n.path} aria-disabled={off} aria-expanded={n.open} class="node" class:on={picked === n.path} class:off style:padding-left="calc(var(--space-6) * {n.depth})">
          <button type="button" class="chev press focus" aria-label={n.open ? `Close ${nameOf(n.path)}` : `Open ${nameOf(n.path)}`} onclick={() => toggle(n)}><Icon name={n.open ? "down" : "next"} /></button>
          <button type="button" class="pick focus" disabled={off} onclick={() => pick(n.path)}><Icon name="folder" /><span class="ellipsis">{nameOf(n.path)}</span>
            {#if n.path === from}<span class="note t-caption muted">Here now</span>{/if}</button>
        </div>
      {/each}
    </div>
    {#if to && !to.write}
      <p class="hint t-small" role="status"><Icon name="lock" />You can only read in {nameOf(picked)}. Pick a folder you can change.</p>
    {:else if notice}
      <p class="hint t-small" role="status"><Icon name="contacts" />{notice}</p>
    {/if}
    <div class="actions">
      <button type="button" class="btn btn-l press focus" onclick={oncancel}>Cancel</button>
      <button type="button" class="btn btn-primary btn-l press focus" disabled={!picked || !to?.write} onclick={() => onmove(picked)} data-testid="move-confirm">
        {picked ? `Move to ${label(picked)}` : "Move"}</button>
    </div>
  </div>
</div>

<style>
  .scrim { position: fixed; inset: 0; z-index: 8; display: flex; align-items: flex-start; justify-content: center; padding: var(--space-16) var(--space-6); background: var(--scrim); }
  .dialog { width: 100%; max-width: var(--page-basis); max-height: calc(100vh - var(--space-16) * 2); overflow: auto; padding: var(--space-7); display: flex; flex-direction: column; gap: var(--space-5); box-shadow: var(--shadow-dialog); }
  .intro { display: flex; flex-direction: column; gap: var(--space-1); }
  .intro h2 { margin: 0; overflow-wrap: anywhere; }
  .ink-2 { margin: 0; color: var(--ink-2); }
  .tree { display: flex; flex-direction: column; padding: var(--space-1); border: var(--hairline) solid var(--border); border-radius: var(--radius-card); background: var(--ground); }
  .node { display: flex; align-items: center; gap: var(--space-1); min-height: var(--control-m); border-radius: var(--radius-input); }
  .node.on { background: var(--accent-tint); color: var(--accent-ink); }
  .chev { width: var(--control-xs); height: var(--control-xs); flex: none; padding: 0; display: flex; align-items: center; justify-content: center; border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: var(--muted); cursor: pointer; }
  .pick { flex: 1; min-width: 0; min-height: var(--control-m); display: flex; align-items: center; gap: var(--space-2); padding: 0 var(--space-3) 0 var(--space-1); border: var(--hairline) solid transparent; border-radius: var(--radius-input); background: transparent; color: inherit; font: inherit; font-size: var(--small-size); font-weight: var(--ui-weight); text-align: left; cursor: pointer; }
  .on .pick { font-weight: var(--body-strong-weight); }
  .off .pick { color: var(--muted); cursor: default; }
  .note { margin-left: auto; }
  .hint { margin: 0; display: flex; gap: var(--space-2); align-items: flex-start; padding: var(--space-3) var(--space-4); border-radius: var(--radius-input); background: var(--hint); border: var(--hairline) solid var(--hint-border); color: var(--ink-2); }
  .error { margin: 0; color: var(--status-error-fg); }
  .actions { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: var(--space-2); }
</style>
