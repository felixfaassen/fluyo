<script lang="ts">
  import { untrack } from "svelte";
  import { listTime } from "../lib/format";
  import { baseName, dav, office, openInDesktop, previewOf, size, type Item } from "../lib/drive";
  import Icon from "./Icon.svelte";

  // Drive canvas row 1, Preview and A Word file; row 7, a locked file: the file beside the list, with
  // what it is, where it is and Download. An Office file opens in its desktop program over WebDAV.
  // Versions turns the panel to the file's versions (row 2).
  let { item, path, where, who, onclose, onversions }: {
    item: Item; path: string; where: string; who: (account: string) => string; onclose: () => void; onversions: () => void;
  } = $props();

  const kind = $derived(previewOf(item.name));
  const app = $derived(office(item.name));
  let text = $state<string | null>(null);
  let failed = $state(false);

  // A text file shows its start: the first 64 KB.
  $effect(() => {
    const p = path;
    text = null;
    failed = false;
    if (untrack(() => kind) !== "text") return;
    const ctl = new AbortController();
    fetch(dav(p), { headers: { Range: "bytes=0-65535" }, credentials: "same-origin", signal: ctl.signal })
      .then((r) => (r.ok ? r.text() : Promise.reject(new Error(String(r.status)))))
      .then((t) => (text = t), () => !ctl.signal.aborted && (failed = true));
    return () => ctl.abort();
  });

  const changed = $derived.by(() => {
    const t = listTime(item.modified, new Date());
    return /^\d\d:\d\d$/.test(t) ? `Today, ${t}` : t;
  });
  const since = $derived(item.lockedSince ? new Date(item.lockedSince).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" }) : "");
</script>

<aside aria-labelledby="pv-h" class="panel card" data-testid="drive-preview">
  <div class="head">
    <span class="title"><span class="label t-small">Preview</span><h2 id="pv-h" class="name">{item.name}</h2></span>
    <button type="button" class="icon-btn press focus" aria-label="Close the preview" onclick={onclose}><Icon name="close" /></button>
  </div>

  {#if kind === "image"}
    <img src={dav(path)} alt={`Preview of ${item.name}`} class="picture" />
  {:else if kind === "pdf"}
    <iframe src={dav(path)} title={`Preview of ${item.name}`} class="pdf"></iframe>
  {:else if kind === "text"}
    {#if text !== null}<pre class="text t-small mono" data-testid="text-preview">{text}</pre>
    {:else if failed}<p class="muted t-small">The preview did not load. Download the file to open it.</p>
    {:else}<p class="muted t-small">Loading the preview…</p>{/if}
  {:else if app}
    <div class="office">
      <span class="what"><span class="tile t-caption" aria-hidden="true">{app.scheme === "ms-word" ? "DOC" : app.scheme === "ms-excel" ? "XLS" : "PPT"}</span>
        <span class="row-text"><span class="t-ui">{app.what}</span><span class="muted t-small">{size(item.size)}</span></span></span>
      <a href={openInDesktop(path)} class="btn btn-primary btn-l press focus open" data-testid="open-in-office">Open in {app.app}</a>
      <span class="muted t-small">{app.app} opens it from the drive and saves back here; each save keeps a version. The first time, {app.app} asks you to sign in to the drive.</span>
    </div>
  {:else}
    <p class="muted t-small">Fluyo shows no preview of this kind of file. Download it to open it.</p>
  {/if}

  {#if item.lockedBy}
    <div role="status" class="lock">
      <Icon name="lock" />
      <span class="row-text"><strong>{who(item.lockedBy)} has it open</strong>
        <span class="t-small">{since ? `Since ${since}. ` : ""}You can open it to read. If you save it while {who(item.lockedBy)} has it, your save lands beside it as a conflict copy, so neither of you loses work.</span></span>
    </div>
  {/if}

  <dl class="facts t-small">
    <dt class="muted">Size</dt><dd>{size(item.size)}</dd>
    <dt class="muted">Changed</dt><dd>{changed}</dd>
    <dt class="muted">In</dt><dd>{where}</dd>
  </dl>
  <div class="acts">
    <a href={dav(path)} download={baseName(path)} class="btn btn-s press focus"><Icon name="download" />Download</a>
    <button type="button" class="btn btn-s press focus" onclick={onversions} data-testid="open-versions"><Icon name="clock" />Versions</button>
  </div>
</aside>

<style>
  .panel { flex: 1 1 var(--picker-width); min-width: 0; max-width: var(--header-text-basis); display: flex; flex-direction: column; gap: var(--space-4); padding: var(--space-6); }
  .head { display: flex; align-items: flex-start; gap: var(--space-3); }
  .title { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: var(--space-1); }
  .label { font-weight: var(--ui-weight); color: var(--label); }
  .name { margin: 0; font-size: var(--ui-size); font-weight: var(--body-strong-weight); overflow-wrap: anywhere; }
  .icon-btn { width: var(--control-m); height: var(--control-m); padding: 0; display: flex; align-items: center; justify-content: center; border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: var(--ink-2); cursor: pointer; }
  .picture { width: 100%; max-height: calc(var(--picker-width) * 1.2); object-fit: contain; border-radius: var(--radius-input); background: var(--ground); border: var(--hairline) solid var(--border); }
  .pdf { width: 100%; height: calc(var(--picker-width) * 1.4); border: var(--hairline) solid var(--border); border-radius: var(--radius-input); background: var(--ground); }
  .text { margin: 0; max-height: var(--picker-width); overflow: auto; padding: var(--space-4); border-radius: var(--radius-input); background: var(--ground); border: var(--hairline) solid var(--border); white-space: pre-wrap; overflow-wrap: anywhere; }
  .office { display: flex; flex-direction: column; gap: var(--space-3); padding: var(--space-4); border-radius: var(--radius-input); background: var(--ground); border: var(--hairline) solid var(--border); }
  .what { display: flex; align-items: center; gap: var(--space-3); }
  .tile { width: var(--avatar-xl); height: var(--avatar-xl); flex: none; border-radius: var(--radius-input); display: flex; align-items: center; justify-content: center; background: var(--accent-tint); color: var(--accent-ink); font-weight: var(--body-strong-weight); }
  .row-text { display: flex; flex-direction: column; gap: var(--space-1); min-width: 0; }
  .open { justify-content: center; text-decoration: none; }
  .lock { display: flex; gap: var(--space-3); padding: var(--space-3) var(--space-4); border-radius: var(--radius-input); background: var(--status-remind-bg); color: var(--status-remind-fg); }
  .lock strong { font-weight: var(--body-strong-weight); }
  .facts { margin: 0; display: grid; grid-template-columns: auto minmax(0, 1fr); gap: var(--space-2) var(--space-4); }
  .facts dd { margin: 0; overflow-wrap: anywhere; }
  .acts { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .acts a { text-decoration: none; }
  p { margin: 0; }
</style>
