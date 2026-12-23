<script lang="ts">
  import { untrack } from "svelte";
  import type { ApiError } from "../lib/api";
  import { howLabel, kindInfo, officeKinds, opening, type How, type OfficeKind, type OrgOpening } from "../lib/opening";
  import { announce } from "../lib/state.svelte";
  import Icon from "./Icon.svelte";

  // Drive canvas row 8 on the Admin page: where Word, Excel and PowerPoint files open for everyone,
  // per kind, and whether people may choose for themselves under Settings › Opening documents.
  let o = $state<OrgOpening | null>(null);
  let error = $state<ApiError | null>(null);
  let saveError = $state("");

  $effect(() => untrack(() => void opening.org().then((x) => (o = x), (e) => (error = e))));

  const hows: How[] = ["ask", "browser", "desktop"];

  let saving: Promise<void> = Promise.resolve();
  function save(say: string) {
    if (!o) return;
    const next = $state.snapshot(o) as OrgOpening;
    saving = saving.then(async () => {
      saveError = "";
      try {
        o = await opening.setOrg(next);
        announce(say);
      } catch (e) {
        saveError = (e as ApiError).message;
        o = await opening.org().catch(() => o);
      }
    });
  }
  function pick(k: OfficeKind, how: How) {
    if (!o) return;
    o[k] = how;
    save(`${kindInfo[k].files} open ${howLabel[how].toLowerCase()} for everyone who did not choose their own.`);
  }
  function toggle() {
    if (!o) return;
    o.choose = !o.choose;
    save(o.choose ? "People may choose where files open for themselves again." : "Everyone opens files the way set here.");
  }
  const chosen = $derived(o ? (o.chosen === 1 ? "1 person chose their own." : `${o.chosen} people chose their own.`) : "");
</script>

<section id="adm-docs" aria-labelledby="adm-docs-h" class="card section" data-testid="admin-documents">
  <div class="section-head">
    <span class="mark" aria-hidden="true"><Icon name="text" /></span>
    <span class="section-text"><h2 id="adm-docs-h" class="t-display-s strong">Opening documents</h2>
      <span class="muted t-small">Where Word, Excel and PowerPoint files open for everyone, unless someone picks their own under Settings.</span></span>
    {#if o}<span class="chip t-caption" class:on={o.editor} data-testid="admin-documents-editor">{o.editor ? "Editing in the browser is running" : "No editing in the browser"}</span>{/if}
  </div>
  {#if error}
    <p class="error t-small">This part did not load. {error.message}</p>
  {:else if o}
    <div class="grid">
      {#each officeKinds as k (k)}
        <label class="field"><span class="label t-small">{kindInfo[k].name}</span>
          <select class="input focus" value={o[k]} onchange={(e) => pick(k, (e.currentTarget as HTMLSelectElement).value as How)} data-testid={`admin-documents-${k}`}>
            {#each hows as h (h)}<option value={h}>{howLabel[h]}</option>{/each}
          </select></label>
      {/each}
    </div>
    <div class="switch-row">
      <span class="row-text"><span class="t-ui">People may choose for themselves</span>
        <span class="muted t-small">Off: everyone opens files the way set above, and Settings shows it without a choice. {chosen}</span></span>
      <button type="button" role="switch" aria-checked={o.choose} aria-label="People may choose for themselves" class="switch press focus" class:checked={o.choose} onclick={toggle} data-testid="admin-documents-choose"><span class="knob"></span></button>
    </div>
    {#if !o.editor}<p class="muted t-small">Without editing in the browser in the deployment, every file opens in the desktop app; <span class="mono">fluyo upgrade --documents</span> adds it.</p>{/if}
    {#if saveError}<p class="error t-small" role="alert">Not saved. {saveError}</p>{/if}
  {/if}
</section>

<style>
  .section { padding: var(--space-6) var(--space-7); display: flex; flex-direction: column; gap: var(--space-5); scroll-margin-top: var(--space-6); }
  .section-head { display: flex; flex-wrap: wrap; gap: var(--space-3); align-items: flex-start; }
  .section-text { flex: 1 1 var(--page-basis); display: flex; flex-direction: column; gap: var(--space-1); }
  .mark { width: var(--control-m); height: var(--control-m); flex: none; border-radius: var(--radius-input); display: flex; align-items: center; justify-content: center; background: var(--accent-tint); color: var(--accent-ink); }
  .strong { margin: 0; font-weight: var(--ui-weight); }
  .chip { display: inline-flex; align-items: center; min-height: var(--badge); padding: 0 var(--space-3); border-radius: var(--radius-pill); background: var(--surface-chip); color: var(--ink-2); font-weight: var(--body-strong-weight); white-space: nowrap; }
  .chip.on { background: var(--avatar-green); color: var(--avatar-green-ink); }
  .grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(var(--step-basis), 100%), 1fr)); gap: var(--space-4) var(--space-6); }
  .field { display: flex; flex-direction: column; gap: var(--space-2); min-width: 0; }
  .label { font-weight: var(--ui-weight); color: var(--label); }
  .input { min-height: var(--control-l); padding: 0 var(--space-3); box-sizing: border-box; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); background: var(--surface); font: inherit; font-size: var(--body-size); color: var(--ink); width: 100%; }
  .switch-row { display: flex; align-items: center; gap: var(--space-3); padding-top: var(--space-4); border-top: var(--hairline) solid var(--divider); }
  .row-text { display: flex; flex-direction: column; flex: 1; min-width: 0; }
  .switch { flex: none; width: var(--tab-pill-w); height: var(--tab-pill-h); padding: calc(var(--hairline) * 3); box-sizing: border-box; display: flex; justify-content: flex-start; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); background: var(--surface-chip); cursor: pointer; }
  .switch.checked { justify-content: flex-end; border-color: var(--accent); background: var(--accent); }
  .knob { width: var(--space-5); height: var(--space-5); border-radius: 50%; background: var(--surface); box-shadow: var(--shadow-raised); }
  .checked .knob { background: var(--on-accent); }
  .error { margin: 0; color: var(--status-error-fg); }
  p { margin: 0; }
</style>
