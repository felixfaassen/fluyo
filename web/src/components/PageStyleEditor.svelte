<script lang="ts">
  import { untrack } from "svelte";
  import Icon from "./Icon.svelte";
  import { api, type ApiError, type Offers, type Period } from "../lib/api";
  import { announce } from "../lib/state.svelte";

  // The look of the public booking and offer pages (docs/booking-style.md), asked for on Calendar canvas row 5.
  // On the Admin page (org): the organisation's style sheet, whether people may add their own and the
  // outside domains for pictures and fonts. Under Settings › Booking link (own): the person's own sheet
  // on top, when the admin allows it. The preview beside it is the booking page itself in an iframe,
  // under the public pages' Content-Security-Policy, showing the sheet as typed before it is saved.
  // A chunk of its own: only these two pages load it.
  let { mode, name, title = "" }: { mode: "org" | "own"; name: string; title?: string } = $props();

  let css = $state(""), people = $state(false), domains = $state("");
  let org = $state(""), allowed = $state(true);
  let saved = $state({ css: "", people: false, domains: "" });
  let loaded = $state(false), loadError = $state(""), saveError = $state(""), saving = $state(false);

  function load() {
    loadError = "";
    const fail = (e: ApiError) => (loadError = e.message);
    if (mode === "org") {
      api.pageStyle().then((p) => {
        [css, people, domains] = [p.css, p.peopleMayAdd, p.domains.join(", ")];
        saved = { css, people, domains };
        loaded = true;
      }, fail);
    } else {
      api.ownStyle().then((s) => {
        [css, org, allowed] = [s.css, s.org, s.allowed];
        saved = { css, people: false, domains: "" };
        loaded = true;
      }, fail);
    }
  }
  $effect(() => untrack(load));

  const changed = $derived(css !== saved.css || people !== saved.people || domains !== saved.domains);
  async function save() {
    saving = true;
    saveError = "";
    try {
      if (mode === "org") {
        const p = await api.setPageStyle({ css, peopleMayAdd: people, domains: domains.split(",").map((d) => d.trim()).filter(Boolean) });
        [css, people, domains] = [p.css, p.peopleMayAdd, p.domains.join(", ")];
        saved = { css, people, domains };
        announce("The look of the booking pages is saved. Every booking page and offer of times has it now.");
      } else {
        const s = await api.setOwnStyle(css);
        [css, org, allowed] = [s.css, s.org, s.allowed];
        saved = { css, people: false, domains: "" };
        announce(css.trim() ? "Your page’s look is saved." : "Your own look is removed. Your page has your organisation’s look.");
      }
    } catch (err) {
      saveError = (err as ApiError).message;
    } finally {
      saving = false;
    }
  }

  // The sheets the preview shows, in the order the page loads them.
  const sheets = $derived(mode === "org" ? [css] : allowed ? [org, css] : [org]);

  // Sample times for the preview: weekdays from tomorrow, the morning and the early afternoon.
  function sample(): Offers {
    const slots: Period[] = [];
    const day = 86_400_000, hour = 3_600_000;
    let d = Math.floor(Date.now() / day) * day;
    while (slots.length < 16) {
      d += day;
      if ([0, 6].includes(new Date(d).getUTCDay())) continue;
      for (const h of [8, 9, 12, 13]) {
        const start = d + h * hour;
        slots.push({ start: new Date(start).toISOString(), end: new Date(start + hour / 2).toISOString() });
      }
    }
    return { name, title, timeZone: "Europe/Amsterdam", lengths: [30, 60], minutes: 30, until: slots.at(-1)?.end ?? "", slots };
  }

  let frame = $state<HTMLIFrameElement>();
  let ready = $state(false);
  $effect(() => {
    const on = (e: MessageEvent) => {
      if (e.origin === location.origin && e.source === frame?.contentWindow && e.data?.type === "fluyo-preview-ready") ready = true;
    };
    addEventListener("message", on);
    return () => removeEventListener("message", on);
  });
  $effect(() => {
    const msg = { type: "fluyo-preview", css: $state.snapshot(sheets), offers: sample() };
    if (ready) frame?.contentWindow?.postMessage(msg, location.origin);
  });
</script>

<section id={mode === "org" ? "adm-style" : undefined} aria-labelledby={`${mode}-style-h`} class="card section">
  <div class="section-head">
    <span class="mark" aria-hidden="true"><Icon name="image" /></span>
    <span class="section-text">
      <h2 id={`${mode}-style-h`} class="t-display-s strong">{mode === "org" ? "Booking page look" : "Your page’s look"}</h2>
      <span class="muted t-small">{mode === "org"
        ? "Your organisation’s colours, fonts and logo on every booking page and offer of times. The app itself keeps the Fluyo look."
        : "Your own style on top of your organisation’s, on your booking page and your offers of times."}</span>
    </span>
  </div>
  {#if loadError}
    <p class="error t-small" role="alert">The look did not load. {loadError} <button type="button" class="link t-small focus" onclick={load}>Try again</button></p>
  {:else if loaded}
    <div class="grid">
      <div class="field">
        {#if mode === "own" && !allowed}
          <p class="muted t-small" data-testid="style-not-allowed">Your organisation’s look applies to your page. An admin can let people add their own on the Admin page.{css.trim() ? " Your saved style is kept, but not shown." : ""}</p>
        {:else}
          <label for={`${mode}-css`} class="label t-small">Style sheet (CSS)</label>
          <textarea id={`${mode}-css`} rows="12" spellcheck="false" class="tpl mono focus" bind:value={css}
            placeholder={".fluyo-page { --accent: …; }\n.fluyo-logo { display: block; background: url(data:image/png;base64,…) left / contain no-repeat; }"} data-testid={`${mode}-style-css`}></textarea>
          <span class="muted t-small">Style the page by its class names, such as .fluyo-title, .fluyo-slot and .fluyo-logo; Fluyo’s docs list them (booking-style.md). No @import. Pictures and fonts come from data: URLs{mode === "org" ? " or the domains below" : " or the domains your admin allowed"}. At most 64 KB.</span>
          {#if mode === "org"}
            <div class="switch-row">
              <span class="row-text"><span class="t-ui">People may add their own style</span><span class="muted t-small">Under Settings › Booking link, on top of this one</span></span>
              <button type="button" role="switch" aria-checked={people} aria-label="People may add their own style" class="switch press focus" class:checked={people} onclick={() => (people = !people)}><span class="knob"></span></button>
            </div>
            <label class="field"><span class="label t-small">Outside domains for pictures and fonts</span>
              <input type="text" bind:value={domains} placeholder="fonts.gstatic.com, cdn.example.com" class="input focus" data-testid="style-domains" />
              <span class="muted t-small">Comma-separated; each allows its subdomains. Empty: only data: URLs.</span></label>
          {/if}
          {#if saveError}<p class="error t-small" role="alert">Not saved. {saveError}</p>{/if}
          <div class="actions">
            <button type="button" class="btn btn-primary btn-l press focus" disabled={!changed || saving} onclick={save}>{saving ? "Saving" : "Save look"}</button>
            {#if changed}<button type="button" class="btn btn-l press focus" onclick={() => ({ css, people, domains } = saved)}>Undo changes</button>{/if}
          </div>
        {/if}
      </div>
      <div class="field">
        <span class="label t-small">{changed ? "Preview, not saved yet" : "Preview"}</span>
        <iframe bind:this={frame} src="/book-preview" title="Preview of the booking page" class="preview" data-testid={`${mode}-style-preview`}></iframe>
        <span class="muted t-small">Sample times. The booking controls and the privacy line stay on screen: the style cannot hide or disable them.</span>
      </div>
    </div>
  {/if}
</section>

<style>
  .section { padding: var(--space-6) var(--space-7); display: flex; flex-direction: column; gap: var(--space-5); scroll-margin-top: var(--space-6); }
  .section-head { display: flex; gap: var(--space-3); align-items: flex-start; }
  .section-text { display: flex; flex-direction: column; gap: var(--space-1); }
  .mark { width: var(--control-m); height: var(--control-m); flex: none; border-radius: var(--radius-input); display: flex; align-items: center; justify-content: center; background: var(--accent-tint); color: var(--accent-ink); }
  .strong { margin: 0; font-weight: var(--ui-weight); }
  .grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(var(--decide-col-min), 100%), 1fr)); gap: var(--space-5) var(--space-7); align-items: start; }
  .field { display: flex; flex-direction: column; gap: var(--space-2); min-width: 0; }
  .label { font-weight: var(--ui-weight); color: var(--label); }
  .tpl { width: 100%; box-sizing: border-box; padding: var(--space-3); resize: vertical; line-height: 1.7; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); background: var(--surface); color: var(--ink); }
  .input { min-height: var(--control-l); padding: 0 var(--space-3); box-sizing: border-box; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); background: var(--surface); font: inherit; font-size: var(--body-size); color: var(--ink); width: 100%; }
  .switch-row { display: flex; align-items: center; gap: var(--space-3); min-height: var(--space-14); padding: var(--space-3) 0; box-sizing: border-box; border-bottom: var(--hairline) solid var(--divider); }
  .row-text { display: flex; flex-direction: column; flex: 1; min-width: 0; }
  .switch { flex: none; width: var(--tab-pill-w); height: var(--tab-pill-h); padding: calc(var(--hairline) * 3); box-sizing: border-box; display: flex; justify-content: flex-start; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); background: var(--surface-chip); cursor: pointer; }
  .switch.checked { justify-content: flex-end; border-color: var(--accent); background: var(--accent); }
  .knob { width: var(--space-5); height: var(--space-5); border-radius: 50%; background: var(--surface); box-shadow: var(--shadow-raised); }
  .checked .knob { background: var(--on-accent); }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .preview { width: 100%; height: calc(var(--space-16) * 9); border: var(--hairline) solid var(--border); border-radius: var(--radius-input); background: var(--ground); }
  .link { padding: 0; border: 0; background: transparent; color: var(--accent); font: inherit; cursor: pointer; }
  .error { margin: 0; color: var(--status-error-fg); }
  p { margin: 0; }
</style>
