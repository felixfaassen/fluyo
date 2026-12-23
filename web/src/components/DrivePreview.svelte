<script lang="ts">
  import { untrack } from "svelte";
  import { listTime } from "../lib/format";
  import { baseName, dav, office, openInDesktop, previewOf, size, type Item } from "../lib/drive";
  import { editorHref } from "../lib/opening";
  import { nav } from "../lib/state.svelte";
  import Icon from "./Icon.svelte";

  // Drive canvas row 1, Preview and A Word file; row 7, a locked file: what a file is, where it is
  // and Download, inside the lightbox (DriveLightbox). An Office file opens in its desktop program over WebDAV.
  // With the editor in the browser on this instance, an Office file also offers Edit in the browser (row 8).
  let { item, path, where, who, editor = false }: { item: Item; path: string; where: string; who: (account: string) => string; editor?: boolean } = $props();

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

<div class="preview" data-testid="drive-preview">
  <div class="stage" class:fill={kind === "image" || kind === "pdf" || kind === "text"}>
    {#if kind === "image"}
      <img src={dav(path)} alt={`Preview of ${item.name}`} class="picture" />
    {:else if kind === "pdf"}
      <iframe src={dav(path)} title={`Preview of ${item.name}`} class="pdf"></iframe>
    {:else if kind === "text"}
      {#if text !== null}<pre class="text t-small mono" data-testid="text-preview">{text}</pre>
      {:else if failed}<p class="muted t-small">The preview did not load. Download the file to open it.</p>
      {:else}<p class="muted t-small">Loading the preview…</p>{/if}
    {:else if app}
      <div class="office card">
        <span class="what"><span class="tile t-caption" aria-hidden="true">{app.scheme === "ms-word" ? "DOC" : app.scheme === "ms-excel" ? "XLS" : "PPT"}</span>
          <span class="row-text"><span class="t-ui">{app.what}</span><span class="muted t-small">{size(item.size)}</span></span></span>
        <span class="opens">
          {#if editor}<a href={editorHref(path)} onclick={(e) => nav(e, editorHref(path))} class="btn btn-primary btn-l press focus open" data-testid="edit-in-browser">Edit in the browser</a>{/if}
          <a href={openInDesktop(path)} class="btn btn-l press focus open" class:btn-primary={!editor} data-testid="open-in-office">Open in {app.app}</a>
        </span>
        <span class="muted t-small">{app.app} opens it from the drive and saves back here; each save keeps a version. The first time, {app.app} asks you to sign in to the drive.</span>
      </div>
    {:else}
      <p class="muted t-small">Fluyo shows no preview of this kind of file. Download it to open it.</p>
    {/if}
  </div>

  <div class="side">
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
    </div>
  </div>
</div>

<style>
  .preview { flex: 1; min-height: 0; display: flex; flex-wrap: wrap; gap: var(--space-6); }
  .stage { flex: 999 1 var(--page-basis); min-width: 0; min-height: 0; display: flex; align-items: center; justify-content: center; }
  .stage.fill { align-self: stretch; }
  .side { flex: 1 1 var(--step-basis); min-width: 0; display: flex; flex-direction: column; gap: var(--space-4); }
  .picture { display: block; max-width: 100%; max-height: 100%; object-fit: contain; border-radius: var(--radius-input); }
  .pdf { width: 100%; height: 100%; min-height: var(--picker-width); border: var(--hairline) solid var(--border); border-radius: var(--radius-input); background: var(--ground); }
  .text { margin: 0; width: 100%; height: 100%; box-sizing: border-box; overflow: auto; padding: var(--space-4); border-radius: var(--radius-input); background: var(--ground); border: var(--hairline) solid var(--border); white-space: pre-wrap; overflow-wrap: anywhere; }
  .office { width: 100%; max-width: var(--today-max); box-sizing: border-box; display: flex; flex-direction: column; gap: var(--space-3); padding: var(--space-6); }
  .what { display: flex; align-items: center; gap: var(--space-3); }
  .tile { width: var(--avatar-xl); height: var(--avatar-xl); flex: none; border-radius: var(--radius-input); display: flex; align-items: center; justify-content: center; background: var(--accent-tint); color: var(--accent-ink); font-weight: var(--body-strong-weight); }
  .row-text { display: flex; flex-direction: column; gap: var(--space-1); min-width: 0; }
  .opens { display: flex; flex-direction: column; gap: var(--space-2); }
  .open { justify-content: center; text-decoration: none; }
  .lock { display: flex; gap: var(--space-3); padding: var(--space-3) var(--space-4); border-radius: var(--radius-input); background: var(--status-remind-bg); color: var(--status-remind-fg); }
  .lock strong { font-weight: var(--body-strong-weight); }
  .facts { margin: 0; display: grid; grid-template-columns: auto minmax(0, 1fr); gap: var(--space-2) var(--space-4); }
  .facts dd { margin: 0; overflow-wrap: anywhere; }
  .acts { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .acts a { text-decoration: none; }
  p { margin: 0; }
</style>
