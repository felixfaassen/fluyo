<script lang="ts">
  import { untrack } from "svelte";
  import Avatar from "../components/Avatar.svelte";
  import ConfirmDialog from "../components/ConfirmDialog.svelte";
  import DriveVersions from "../components/DriveVersions.svelte";
  import Icon from "../components/Icon.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { ApiError } from "../lib/api";
  import { baseName, conflictOf, dav, drive, href, join, parent, People, personName, remove, segments, type Item } from "../lib/drive";
  import { ignored } from "../lib/keys";
  import { modal } from "../lib/modal";
  import { desktopHref, editorHref, editorMessage, kindInfo, officeKind, openInEditor, postToFrame, presence, viewers, type Editing, type Viewer } from "../lib/opening";
  import { announce, go, nav, session } from "../lib/state.svelte";

  // Drive canvas row 8, the editor page: Collabora Online in a frame on its own host, with one bar
  // above it: back to the folder, the file's name and folder, its saved state, who else is in it, Open
  // in Word and Versions. F or the button takes the document to the whole screen, Esc brings the bar
  // back. While Word holds the file the editor opens to read, with one slim line that says so, and it
  // switches to editing by itself once the lock ends; a conflict copy beside the file gets a slim line too.
  let { path }: { path: string } = $props();

  const name = $derived(baseName(path));
  const folder = $derived(parent(path));
  const kind = $derived(officeKind(name));
  const app = $derived(kind ? kindInfo[kind].app : "the desktop app");
  const tile = $derived(kind ? kindInfo[kind].tile : "");
  const own = $derived(`/${People}/${session.user.toLowerCase()}`);
  const frameName = "fluyo-editor";

  let editing = $state<Editing | null>(null);
  let error = $state<ApiError | null>(null);
  let siblings = $state<Item[]>([]);
  let canWrite = $state(false);
  let full = $state(false);
  let versions = $state(false);
  let deleting = $state(false);
  let busy = $state(false);
  let saved = $state("");
  let saving = $state(false);
  let people = $state<Viewer[]>([]);
  let frame = $state<HTMLIFrameElement>();

  const item = $derived(siblings.find((i) => i.name === name));
  const others = $derived(people.filter((p) => !p.self).map((p) => p.name));

  /** A folder as people say it: your own folder is Your folder. */
  function label(p: string): string {
    if (p === own) return "Your folder";
    const s = segments(p);
    if (s[0] === People && s.length === 2) return s[1];
    return s.at(-1) ?? "";
  }
  const crumbs = $derived.by(() => {
    const s = segments(folder);
    const out = [{ label: "Drive", href: "/drive" }];
    for (let i = 1; i <= s.length; i++) {
      const sub = "/" + s.slice(0, i).join("/");
      if (sub === `/${People}`) continue;
      out.push({ label: label(sub), href: href(sub) });
    }
    return out;
  });

  const time = (iso: string) => new Date(iso).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" });

  async function listFolder() {
    try {
      const l = await drive.list(folder);
      siblings = l.items;
      canWrite = l.access.write;
    } catch {
      // The editor still opens; the folder's lines stay away.
    }
  }

  let ctl: AbortController | null = null;
  async function open() {
    ctl?.abort();
    const c = (ctl = new AbortController());
    try {
      const e = await openInEditor(path, c.signal);
      if (c.signal.aborted) return;
      [editing, error] = [e, null];
    } catch (e) {
      if (!c.signal.aborted) error = e as ApiError;
    }
  }
  $effect(() => {
    void path;
    untrack(() => {
      [editing, error, people, saved, versions] = [null, null, [], "", false];
      void listFolder().then(() => {
        if (item) saved = `Saved ${time(item.modified)}${item.lockedBy && !item.inBrowser ? ` by ${personName(item.lockedBy)}` : ""}`;
      });
      void open();
    });
    return () => ctl?.abort();
  });

  // The form goes into the frame once both are there; a new token (editing open again) posts again.
  $effect(() => {
    const e = editing;
    if (!e || !frame) return;
    untrack(() => postToFrame(e, frameName));
  });

  // While Word holds the lock the file opens to read; once the lock ends it opens again, to edit.
  $effect(() => {
    if (!editing?.readOnly || !editing.lockedBy) return;
    const t = setInterval(async () => {
      await listFolder();
      const it = siblings.find((i) => i.name === name);
      if (it && (!it.lockedBy || it.inBrowser)) {
        announce(`${name} is free again: it opens to edit.`);
        void open();
      }
    }, 15_000);
    return () => clearInterval(t);
  });

  // The editor's messages (Collabora's PostMessage API), from its own origin only.
  const origin = $derived(editing ? new URL(editing.url, location.href).origin : "");
  function send(id: string, values: Record<string, unknown> = {}) {
    frame?.contentWindow?.postMessage(JSON.stringify({ MessageId: id, SendTime: Date.now(), Values: values }), origin);
  }
  function message(ev: MessageEvent) {
    if (!origin || ev.origin !== origin || ev.source !== frame?.contentWindow) return;
    const m = editorMessage(ev.data);
    if (!m) return;
    switch (m.id) {
      case "App_LoadingStatus":
        if (m.values.Status === "Frame_Ready") send("Host_PostmessageReady");
        if (m.values.Status === "Document_Loaded") send("Get_Views");
        break;
      case "Get_Views_Resp":
        people = viewers(m.values);
        break;
      case "View_Added":
        people = [...people.filter((p) => p.id !== String(m.values.ViewId ?? "")), ...viewers([m.values])];
        break;
      case "View_Removed":
        people = people.filter((p) => p.id !== String(m.values.ViewId ?? ""));
        break;
      case "Doc_ModifiedStatus":
        saving = !!m.values.Modified;
        if (!saving) saved = `Saved ${time(new Date().toISOString())}`;
        break;
      case "Action_Save_Resp":
        if (m.values.success !== false) [saving, saved] = [false, `Saved ${time(new Date().toISOString())}`];
        break;
      case "UI_Close":
        go(href(folder));
        break;
    }
  }

  // Full screen: F or the button, Esc leaves. Keys typed in the document stay in the frame.
  function key(e: KeyboardEvent) {
    if (versions && e.key === "Escape" && !document.querySelector("[role=alertdialog]")) {
      e.preventDefault();
      versions = false;
      return;
    }
    if (versions || deleting || document.querySelector("[aria-modal=true]")) return;
    if (e.key === "Escape" && full) {
      e.preventDefault();
      e.stopPropagation();
      full = false;
    } else if (!ignored(e) && (e.key === "f" || e.key === "F") && editing) {
      e.preventDefault();
      full = !full;
    }
  }

  // A conflict copy beside this file.
  const conflict = $derived.by(() => {
    for (const it of siblings) {
      const c = conflictOf(it.name);
      if (c && c.original === name) return { copy: it.name, ...c };
    }
    return null;
  });
  async function deleteCopy() {
    if (!conflict) return;
    busy = true;
    try {
      await remove(join(folder, conflict.copy));
      announce(`Deleted ${conflict.copy}.`);
    } catch (e) {
      announce((e as ApiError).message);
    } finally {
      [busy, deleting] = [false, false];
      await listFolder();
    }
  }

  const readOnlyLine = $derived.by(() => {
    if (!editing?.readOnly) return null;
    if (editing.lockedBy) return { title: `Read only: ${personName(editing.lockedBy)} has it open in ${app}`, text: "Editing opens by itself once the file is closed there." };
    return { title: "Read only", text: "You may read this folder, not change what is in it." };
  });
  const presenceText = $derived(editing?.readOnly && editing.lockedBy ? `${personName(editing.lockedBy)} has it open in ${app}` : others.length ? presence(others) : "");
  const faces = $derived(editing?.readOnly && editing.lockedBy ? [personName(editing.lockedBy)] : others);
  const stateText = $derived(saving ? "Saving…" : saved);

  const errorKind = $derived(error?.status === 501 ? "off" : error?.status === 422 ? "type" : error?.status === 403 ? "closed" : error?.status === 404 ? "gone" : error ? "error" : "");
</script>

<svelte:window onkeydown={key} onmessage={message} />

<div class="doc doc-page" class:full data-testid="document-page">
  <header class="bar">
    {#if !full}<a href={href(folder)} onclick={(e) => nav(e, href(folder))} class="icon-btn press focus" aria-label={`Back to ${label(folder) || "the drive"}`} data-back=""><Icon name="back" /></a>{/if}
    <span class="tile t-caption {kind ?? ''}" aria-hidden="true">{tile}</span>
    <span class="name-block">
      <h1 class="t-ui name">{name}</h1>
      {#if !full}
        <nav aria-label="Where this file is" class="where t-caption">
          {#each crumbs as c, i (c.href)}{#if i}<span aria-hidden="true">›</span>{/if}<a href={c.href} onclick={(e) => nav(e, c.href)} class="focus">{c.label}</a>{/each}
          {#if stateText}<span aria-hidden="true">·</span><span role="status" data-testid="saved-state">{stateText}</span>{/if}
        </nav>
      {/if}
    </span>
    {#if faces.length}
      <div role="group" aria-label="Who else is in this document" class="people" data-testid="presence">
        <span class="faces">{#each faces as p (p)}<span class="face"><Avatar person={p} size="s" /></span>{/each}</span>
        <span class="t-small ink-2 desktop-only">{presenceText}</span>
      </div>
    {/if}
    <span class="acts">
      {#if editing?.readOnly}<span class="chip ro t-caption">Read only</span>{/if}
      {#if !full}
        {#if desktopHref(path)}<a href={desktopHref(path)} class="btn btn-s press focus desktop-only" data-testid="editor-open-desktop">Open in {app}</a>{/if}
        <button type="button" class="btn btn-s press focus" onclick={() => (versions = true)} data-testid="editor-versions"><Icon name="clock" />Versions</button>
        <a href={dav(path)} download={name} class="btn btn-s press focus phone-only">Download</a>
        <button type="button" class="icon-btn bordered press focus desktop-only" aria-label="Full screen" title="Full screen" aria-keyshortcuts="F" onclick={() => (full = true)} disabled={!editing} data-testid="editor-full"><Icon name="maximize" /></button>
      {:else}
        <button type="button" class="btn btn-s press focus" aria-keyshortcuts="Escape" onclick={() => (full = false)} data-testid="editor-exit-full"><Icon name="minimize" />Exit full screen<kbd class="key">Esc</kbd></button>
      {/if}
    </span>
  </header>

  {#if readOnlyLine}
    <div role="status" class="line" data-testid="editor-read-only"><Icon name="lock" /><span class="line-text t-small"><strong>{readOnlyLine.title}.</strong> {readOnlyLine.text}</span></div>
  {/if}
  {#if conflict && editing}
    <div role="status" class="line" data-testid="editor-conflict">
      <Icon name="copy" />
      <span class="line-text t-small"><strong>A conflict copy sits beside this file.</strong> {personName(conflict.by)} saved at {time(conflict.at.toISOString())} while someone had it open; that save is kept beside it, so nothing was overwritten.</span>
      <span class="line-acts">
        <a href={editorHref(join(folder, conflict.copy))} onclick={(e) => nav(e, editorHref(join(folder, conflict.copy)))} class="btn btn-s press focus">Open the copy beside this one</a>
        {#if canWrite}<button type="button" class="btn btn-s press focus" onclick={() => (deleting = true)}>Delete the copy</button>{/if}
      </span>
    </div>
  {/if}

  <div class="stage">
    {#if errorKind === "off"}
      <States title="Editing in the browser is not set up here" text={`Open the file in ${app} on your computer, or download it. An admin can add editing in the browser to the deployment.`} action="Back to the folder" href={href(folder)} />
    {:else if errorKind === "type"}
      <States title="The browser does not edit this file" text="Open it in its own program on your computer, or download it." action="Back to the folder" href={href(folder)} />
    {:else if errorKind === "closed"}
      <States title={`${name} is closed to you`} text="You are in no group that opens its folder. An admin decides who is in each group." action="Back to the drive" href="/drive" />
    {:else if errorKind === "gone"}
      <States title={`${name} is not there`} text="Someone may have moved, renamed or deleted it." action="Back to the folder" href={href(folder)} />
    {:else if error}
      <States title={`${name} did not open`} text="Fluyo could not reach the editor. The file is safe. Try again in a moment." {error} onretry={open} action="Back to the folder" href={href(folder)} />
    {:else if !editing}
      <Skeleton label={`Opening ${name}`} />
    {:else}
      <iframe bind:this={frame} name={frameName} title={`${name}, in the editor`} class="frame" allow="clipboard-read; clipboard-write; fullscreen" data-testid="editor-frame"></iframe>
    {/if}
  </div>
</div>

{#if versions && item}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="scrim" onclick={(e) => e.target === e.currentTarget && (versions = false)}>
    <div role="dialog" aria-modal="true" use:modal aria-labelledby="ev-h" class="box card pop-in">
      <div class="box-head"><h2 id="ev-h" class="t-ui name">Versions of {name}</h2>
        <button type="button" class="icon-btn press focus" aria-label="Close the versions" onclick={() => (versions = false)}><Icon name="close" /></button></div>
      <DriveVersions {item} {path} folder={label(folder)} {canWrite} onrestored={() => { versions = false; void listFolder(); void open(); }} />
    </div>
  </div>
{/if}

{#if deleting && conflict}
  <ConfirmDialog title={`Delete ${conflict.copy}?`} text={`The copy disappears for everyone who opens ${label(folder)}, and from every computer where the drive is mounted. You can't bring it back from here.`}
    confirm="Delete" cancel="Keep it" {busy} onconfirm={deleteCopy} oncancel={() => (deleting = false)} />
{/if}

<style>
  .doc { display: flex; flex-direction: column; min-height: 100vh; height: 100vh; background: var(--surface); }
  .doc.full { position: fixed; inset: 0; z-index: 7; }
  .bar { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-3); padding: var(--space-2) var(--space-16) var(--space-2) var(--space-3); border-bottom: var(--hairline) solid var(--divider); background: var(--surface); }
  .full .bar { padding: var(--space-1) var(--space-4); }
  .tile { width: var(--avatar-m); height: var(--avatar-m); flex: none; border-radius: var(--radius-input); display: flex; align-items: center; justify-content: center; font-weight: var(--body-strong-weight); background: var(--divider); color: var(--ink-2); }
  .tile.word { background: var(--accent-tint); color: var(--accent-ink); }
  .tile.excel { background: var(--avatar-teal); color: var(--avatar-teal-ink); }
  .tile.powerpoint { background: var(--avatar-warm); color: var(--avatar-warm-ink); }
  .name-block { flex: 1 1 var(--step-basis); min-width: 0; display: flex; flex-direction: column; }
  .name { margin: 0; font-weight: var(--body-strong-weight); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .where { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-1); color: var(--muted); }
  .where a { color: var(--muted); text-decoration: none; border: var(--hairline) solid transparent; border-radius: var(--radius-input); }
  .people { display: flex; align-items: center; gap: var(--space-2); }
  .faces { display: flex; padding-left: var(--space-2); }
  .face { margin-left: calc(var(--space-2) * -1); border-radius: var(--radius-pill); }
  .acts { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .chip { display: inline-flex; align-items: center; min-height: var(--control-s); padding: 0 var(--space-3); border-radius: var(--radius-pill); font-weight: var(--body-strong-weight); white-space: nowrap; }
  .ro { background: var(--status-remind-bg); color: var(--status-remind-fg); }
  .icon-btn { width: var(--control-m); height: var(--control-m); padding: 0; flex: none; display: flex; align-items: center; justify-content: center; border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: var(--ink); cursor: pointer; }
  .icon-btn.bordered { border-color: var(--border-control); color: var(--ink-2); }
  .btn { text-decoration: none; }
  .line { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-3); min-height: var(--control-m); padding: var(--space-1) var(--space-3) var(--space-1) var(--space-4); box-sizing: border-box; border-bottom: var(--hairline) solid var(--divider); background: var(--status-remind-bg); color: var(--status-remind-fg); }
  .line-text { flex: 1 1 var(--page-basis); min-width: 0; }
  .line-text strong { font-weight: var(--body-strong-weight); }
  .line-acts { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .stage { flex: 1; min-height: 0; display: flex; flex-direction: column; background: var(--ground); }
  .frame { flex: 1; width: 100%; border: 0; background: var(--surface); }
  .ink-2 { color: var(--ink-2); }
  .scrim { position: fixed; inset: 0; z-index: 8; display: flex; align-items: stretch; justify-content: center; padding: var(--space-8); background: var(--scrim); }
  .box { width: 100%; max-width: var(--decide-max); box-sizing: border-box; display: flex; flex-direction: column; gap: var(--space-4); padding: var(--space-6); box-shadow: var(--shadow-dialog); overflow: auto; }
  .box-head { display: flex; align-items: center; gap: var(--space-3); }
  .box-head h2 { flex: 1; }
</style>
