<script lang="ts">
  import { untrack } from "svelte";
  import Icon from "../components/Icon.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import type { ApiError } from "../lib/api";
  import { personName } from "../lib/drive";
  import { longDate } from "../lib/format";
  import { howLabel, kindInfo, officeKinds, opening, type How, type OfficeKind, type Opening } from "../lib/opening";
  import { announce, nav } from "../lib/state.svelte";

  // Drive canvas row 8, Settings › Opening documents: where each kind of Office file opens for you,
  // within the default an admin sets. With choosing switched off by the admin the page shows the
  // default without a choice.
  let o = $state<Opening | null>(null);
  let error = $state<ApiError | null>(null);
  let saveError = $state("");

  function load() {
    error = null;
    opening.get().then((x) => (o = x), (e) => (error = e));
  }
  $effect(() => untrack(load));

  const hows: How[] = ["ask", "browser", "desktop"];
  const exts: Record<OfficeKind, string> = { word: ".docx, .doc, .odt, .rtf", excel: ".xlsx, .xls, .ods", powerpoint: ".pptx, .ppt, .odp" };

  async function pick(kind: OfficeKind, how: How | "") {
    saveError = "";
    try {
      o = await opening.set(kind, how);
      const files = kindInfo[kind].files;
      announce(how === "" ? `${files} follow the default again.` : `${files}: ${howLabel[how].toLowerCase()}.`);
    } catch (e) {
      saveError = (e as ApiError).message;
      load();
    }
  }

  const sub = $derived.by(() => {
    if (!o) return "";
    const who = o.setBy ? ` ${personName(o.setBy)} set that default.` : "";
    if (!o.choose) return `Your organisation opens these files the same way for everyone.${who}`;
    return `Unless you pick something else, they open the way your organisation's default says.${who}`;
  });
  const since = (k: OfficeKind) => {
    const c = o?.[k];
    if (!c) return "";
    if (c.own) return c.at ? `You chose this on ${longDate(new Date(c.at))}` : "Your choice";
    return "Your organisation's default";
  };
</script>

<div class="column">
  <header class="title">
    <span class="label t-small">Settings</span>
    <h1 class="t-display-xl page-title">Opening documents</h1>
    <p class="muted">Where Word, Excel and PowerPoint files open when you click them in the drive or in a mail. The ⋯ menu on a file always offers both ways.</p>
  </header>

  {#if error}
    <States title="Your settings did not load" text="Fluyo could not reach the server. Try again in a moment." {error} onretry={load} />
  {:else if !o}
    <Skeleton label="Loading where documents open" />
  {:else}
    <section aria-labelledby="op-h" class="card box">
      <div class="box-head"><h2 id="op-h" class="t-display-s strong">For each kind of file</h2><span class="muted t-small" data-testid="opening-default">{sub}</span></div>
      {#if !o.editor}
        <p class="note t-small"><Icon name="alert" />Editing in the browser is not set up here, so a file set to the browser opens in its desktop app.</p>
      {/if}
      <div class="kinds">
        {#each officeKinds as k (k)}
          {@const info = kindInfo[k]}
          <div class="kind" data-testid="opening-kind">
            <span class="tile t-caption {k}" aria-hidden="true">{info.tile}</span>
            <span class="kind-text"><label for={`op-${k}`} class="t-ui">{info.name}</label><span class="t-small muted">{exts[k]}</span></span>
            <span class="pick">
              <select id={`op-${k}`} class="input focus" value={o[k].how} disabled={!o.choose} onchange={(e) => pick(k, (e.currentTarget as HTMLSelectElement).value as How)}>
                {#each hows as h (h)}<option value={h}>{howLabel[h]}</option>{/each}
              </select>
              <span class="t-caption muted">{since(k)}{#if o[k].own && o.choose} · <button type="button" class="link focus" onclick={() => pick(k, "")}>Use the default ({howLabel[o[k].default].toLowerCase()})</button>{/if}</span>
            </span>
          </div>
        {/each}
      </div>
      {#if saveError}<p class="error t-small" role="alert">Not saved. {saveError}</p>{/if}
    </section>

    <section aria-labelledby="od-h" class="card box">
      <div class="box-head"><h2 id="od-h" class="t-display-s strong">Your desktop apps</h2>
        <span class="muted t-small">Word, Excel, PowerPoint and LibreOffice open the file from the drive and save back here; each save keeps a version.</span></div>
      <p class="hint t-small"><Icon name="lock" /><span>The first time on a computer, the app asks you to sign in to the drive with an app password, never your Fluyo password. Make one for each computer in a terminal with <span class="mono">fluyo app-password new</span>.</span></p>
    </section>

    <p class="t-small"><a href="/settings/signature" onclick={(e) => nav(e, "/settings/signature")} class="focus">Back to Settings</a></p>
  {/if}
</div>

<style>
  .title { display: flex; flex-direction: column; gap: var(--space-1); }
  .title p { margin: 0; }
  .label { font-weight: var(--ui-weight); color: var(--label); }
  .box { display: flex; flex-direction: column; gap: var(--space-5); padding: var(--space-6) var(--space-7); }
  .box-head { display: flex; flex-direction: column; gap: var(--space-1); }
  .strong { margin: 0; font-weight: var(--ui-weight); }
  .kinds { display: flex; flex-direction: column; }
  .kind { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3) var(--space-4); padding: var(--space-4) 0; border-top: var(--hairline) solid var(--divider); }
  .kind:first-child { border-top: 0; }
  .tile { width: var(--avatar-xl); height: var(--avatar-xl); flex: none; border-radius: var(--radius-input); display: flex; align-items: center; justify-content: center; font-weight: var(--body-strong-weight); }
  .tile.word { background: var(--accent-tint); color: var(--accent-ink); }
  .tile.excel { background: var(--avatar-teal); color: var(--avatar-teal-ink); }
  .tile.powerpoint { background: var(--avatar-warm); color: var(--avatar-warm-ink); }
  .kind-text { flex: 1 1 var(--step-basis); min-width: 0; display: flex; flex-direction: column; }
  .pick { flex: 0 1 var(--picker-width); display: flex; flex-direction: column; gap: var(--space-1); min-width: 0; }
  .input { min-height: var(--control-l); padding: 0 var(--space-3); box-sizing: border-box; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); background: var(--surface); font: inherit; font-size: var(--body-size); color: var(--ink); width: 100%; }
  .link { padding: 0; border: 0; background: transparent; color: var(--accent); font: inherit; cursor: pointer; text-decoration: underline; }
  .hint, .note { margin: 0; display: flex; gap: var(--space-3); align-items: flex-start; padding: var(--space-3) var(--space-4); border-radius: var(--radius-input); background: var(--hint); border: var(--hairline) solid var(--hint-border); color: var(--ink-2); }
  .error { margin: 0; color: var(--status-error-fg); }
  a { color: var(--accent); }
  p { margin: 0; }
</style>
