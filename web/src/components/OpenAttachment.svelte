<script lang="ts">
  import { untrack } from "svelte";
  import { api, ApiError, type Attachment } from "../lib/api";
  import { baseName, conflictOf, drive, join, parent, People, segments, upload } from "../lib/drive";
  import { modal } from "../lib/modal";
  import { desktopHref, editorHref, kindInfo, officeKind, opening, type Opening } from "../lib/opening";
  import { announce, go, session } from "../lib/state.svelte";

  // Drive canvas row 8, from a mail attachment: to edit an Office file Fluyo first saves a copy to the
  // drive, so the changes and versions live there and the mail keeps the original. Alma suggests the
  // folder where a file this attachment is about already lives; then it opens in the browser or in the
  // desktop program, as the person chose for that kind of file.
  let { file, subject, onclose }: { file: Attachment; subject: string; onclose: () => void } = $props();

  const kind = $derived(officeKind(file.name));
  const info = $derived(kind ? kindInfo[kind] : null);
  const own = $derived(`/${People}/${session.user.toLowerCase()}`);

  let settings = $state<Opening | null>(null);
  let folders = $state<{ path: string; label: string }[]>([]);
  let suggested = $state<{ path: string; because: string } | null>(null);
  let dir = $state("");
  let how = $state<"browser" | "desktop">("browser");
  let busy = $state(false);
  let error = $state("");

  const where = (p: string) => (p === own ? "Your folder" : segments(p).join(" › "));

  /** The folder of a file in the drive whose name this attachment's name starts with: offer-havenkwartier-comments.docx finds offer-havenkwartier.docx. */
  async function suggest(): Promise<{ path: string; because: string } | null> {
    const stem = file.name.replace(/\.[^.]+$/, "");
    const parts = stem.split(/(?=[-_ ])/);
    for (let n = parts.length; n >= 1; n--) {
      const q = parts.slice(0, n).join("").trim();
      if (q.length < 4) break;
      const hits = (await drive.search(q).catch(() => [] as string[])).filter((p) => /\.[^./]+$/.test(baseName(p)) && baseName(p) !== file.name && !conflictOf(baseName(p)));
      if (hits.length) return { path: parent(hits[0]), because: baseName(hits[0]) };
    }
    return null;
  }

  $effect(() => {
    untrack(async () => {
      const [o, top, s] = await Promise.all([opening.get().catch(() => null), drive.list("/").catch(() => null), suggest()]);
      settings = o;
      if (o && kind) how = o.editor && o[kind].how !== "desktop" ? "browser" : "desktop";
      const list = (top?.items ?? []).filter((i) => i.dir && i.name !== People).map((i) => ({ path: "/" + i.name, label: i.name }));
      const mine = { path: own, label: "Your folder" };
      suggested = s;
      folders = [...(s ? [{ path: s.path, label: where(s.path) }] : []), mine, ...list.filter((f) => f.path !== s?.path)];
      dir = s?.path ?? own;
    });
  });

  /** A name not yet in the folder: offer.docx, else offer (2).docx. */
  async function freeName(folder: string): Promise<string> {
    const taken = new Set((await drive.list(folder)).items.map((i) => i.name.toLowerCase()));
    const dot = file.name.lastIndexOf(".");
    const [stem, ext] = dot > 0 ? [file.name.slice(0, dot), file.name.slice(dot)] : [file.name, ""];
    for (let n = 1; ; n++) {
      const name = n === 1 ? file.name : `${stem} (${n})${ext}`;
      if (!taken.has(name.toLowerCase())) return name;
    }
  }

  async function save() {
    busy = true;
    error = "";
    try {
      const res = await fetch(api.fileHref(file), { credentials: "same-origin", headers: { "Fluyo-Client": "web" } }).catch(() => null);
      if (!res?.ok) throw new ApiError(res?.status ?? 0, "Fluyo could not fetch the attachment. Try again in a moment.", "");
      const blob = await res.blob();
      const put = await upload(blob, join(dir, await freeName(dir)), () => {});
      announce(`Saved ${baseName(put.path)} in ${where(dir)}.`);
      onclose();
      if (how === "browser") go(editorHref(put.path));
      else {
        const a = document.createElement("a");
        a.href = desktopHref(put.path) ?? "";
        document.body.append(a);
        a.click();
        a.remove();
      }
    } catch (e) {
      error = (e as ApiError).message;
    } finally {
      busy = false;
    }
  }

  let box = $state<HTMLElement>();
  $effect(() => {
    const back = document.activeElement as HTMLElement | null;
    box?.querySelector<HTMLElement>("select")?.focus();
    return () => back?.focus?.();
  });
  const editor = $derived(!!settings?.editor);
  const yours = $derived(kind && settings?.[kind].own && settings[kind].how === "browser" ? `Your choice for ${info?.files}` : "");
</script>

<svelte:window onkeydown={(e) => e.key === "Escape" && !busy && onclose()} />

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="scrim" onclick={(e) => e.target === e.currentTarget && !busy && onclose()} data-testid="open-attachment">
  <div bind:this={box} role="dialog" aria-modal="true" use:modal aria-labelledby="oa-h" aria-describedby="oa-t" class="dialog card pop-in">
    <div class="head">
      <span class="tile t-caption {kind ?? ''}" aria-hidden="true">{info?.tile ?? ""}</span>
      <span class="head-text"><h2 id="oa-h" class="t-display-m">Open {file.name}</h2>
        <span id="oa-t" class="ink-2 t-small">To edit it, Fluyo first saves a copy to the drive, so your changes and versions live there. The mail keeps the original.</span></span>
    </div>

    <label class="field"><span class="label t-small">Save it in</span>
      <select class="input focus" bind:value={dir} disabled={!folders.length} data-testid="open-attachment-folder">
        {#each folders as f (f.path)}<option value={f.path}>{f.label}</option>{/each}
      </select>
      {#if suggested}<span class="why t-small muted"><span class="pill t-caption" title={`Alma suggested this folder: ${suggested.because} lives there`}>Alma</span>suggests {where(suggested.path)}: {suggested.because} lives there{subject ? `, and this mail is about “${subject}”` : ""}.</span>{/if}
    </label>

    <fieldset class="opts">
      <legend class="label t-small">Then open it</legend>
      {#if editor}
        <label class="opt" class:on={how === "browser"}><input type="radio" name="oa-how" value="browser" bind:group={how} />
          <span class="opt-text"><span class="strong">Edit in the browser</span>{#if yours}<span class="t-small ink-2">{yours}</span>{/if}</span></label>
      {/if}
      <label class="opt" class:on={how === "desktop"}><input type="radio" name="oa-how" value="desktop" bind:group={how} />
        <span class="opt-text"><span class="strong">Open in {info?.app ?? "the desktop app"} on this computer</span></span></label>
    </fieldset>

    {#if error}<p class="error t-small" role="alert">Not saved. {error}</p>{/if}
    <div class="actions">
      <a href={api.fileHref(file)} download={file.name} class="btn btn-ghost btn-l press focus read" onclick={onclose}>Only read it, without saving</a>
      <span class="space"></span>
      <button type="button" class="btn btn-l press focus" onclick={onclose} disabled={busy}>Cancel</button>
      <button type="button" class="btn btn-primary btn-l press focus" onclick={save} disabled={busy || !dir} data-testid="open-attachment-save">{busy ? "Saving…" : "Save and open"}</button>
    </div>
  </div>
</div>

<style>
  .scrim { position: fixed; inset: 0; z-index: 8; display: flex; align-items: flex-start; justify-content: center; padding: var(--space-16) var(--space-4) var(--space-8); background: var(--scrim); box-sizing: border-box; overflow: auto; }
  .dialog { width: 100%; max-width: var(--today-max); box-sizing: border-box; padding: var(--space-7); display: flex; flex-direction: column; gap: var(--space-5); box-shadow: var(--shadow-dialog); }
  .head { display: flex; gap: var(--space-4); align-items: flex-start; }
  .head-text { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: var(--space-1); }
  .head h2 { margin: 0; overflow-wrap: anywhere; }
  .tile { width: var(--avatar-xl); height: var(--avatar-xl); flex: none; border-radius: var(--radius-input); display: flex; align-items: center; justify-content: center; font-weight: var(--body-strong-weight); background: var(--divider); color: var(--ink-2); }
  .tile.word { background: var(--accent-tint); color: var(--accent-ink); }
  .tile.excel { background: var(--avatar-teal); color: var(--avatar-teal-ink); }
  .tile.powerpoint { background: var(--avatar-warm); color: var(--avatar-warm-ink); }
  .field { display: flex; flex-direction: column; gap: var(--space-2); }
  .label { font-weight: var(--ui-weight); color: var(--label); padding: 0; }
  .input { min-height: var(--control-l); padding: 0 var(--space-3); box-sizing: border-box; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); background: var(--surface); font: inherit; font-size: var(--body-size); color: var(--ink); width: 100%; }
  .why { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .pill { display: inline-flex; align-items: center; min-height: var(--badge); padding: 0 var(--space-2); border-radius: var(--radius-pill); background: var(--accent-tint); color: var(--accent-ink); font-weight: var(--body-strong-weight); }
  .opts { margin: 0; padding: 0; border: 0; display: flex; flex-direction: column; gap: var(--space-2); }
  .opts legend { margin-bottom: var(--space-2); }
  .opt { display: flex; gap: var(--space-3); align-items: center; padding: var(--space-3) var(--space-4); border: var(--hairline) solid var(--border-control); border-radius: var(--radius-card); cursor: pointer; }
  .opt.on { border-color: var(--accent); background: var(--accent-tint); }
  .opt input { width: var(--icon-m); height: var(--icon-m); margin: 0; accent-color: var(--accent); }
  .opt-text { display: flex; flex-direction: column; }
  .strong { font-weight: var(--body-strong-weight); }
  .actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .space { flex: 1; }
  .read { color: var(--accent); text-decoration: none; }
  .error { margin: 0; color: var(--status-error-fg); }
  .ink-2 { color: var(--ink-2); }
</style>
