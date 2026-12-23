<script lang="ts">
  import { untrack } from "svelte";
  import Icon from "../components/Icon.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { api, ApiError, type Policy, type Signature } from "../lib/api";
  import { aheadLabel, choices, noticeLabel } from "../lib/booking";
  import { renderSignature } from "../lib/signature";
  import { announce, nav } from "../lib/state.svelte";

  // Admin, Calendar canvas row 6 and Drive canvas row 5: the settings for everyone. The calendar settings, booking links (the policy
  // every booking page and offer keeps to) and the signature for everyone. The server refuses anyone but an admin (403); every
  // change saves at once and lands in the audit log.
  let policy = $state<Policy | null>(null);
  let sig = $state<Signature | null>(null);
  let error = $state<ApiError | null>(null);
  let saveError = $state("");
  let template = $state("");

  function load() {
    error = null;
    api.policy().then((p) => (policy = p), (e) => (error = e));
    api.signature().then((s) => { sig = s; template = s.template; }, () => {});
  }
  $effect(() => untrack(load));
  // A link to a section (/admin#adm-sig) lands on it once the page has loaded.
  $effect(() => {
    if (policy && location.hash) untrack(() => document.getElementById(location.hash.slice(1))?.scrollIntoView());
  });

  let saving: Promise<void> = Promise.resolve();
  function savePolicy(say: string) {
    if (!policy) return;
    const next = $state.snapshot(policy) as Policy;
    saving = saving.then(async () => {
      saveError = "";
      try {
        policy = await api.setPolicy(next);
        announce(say);
      } catch (err) {
        saveError = (err as ApiError).message;
        policy = await api.policy().catch(() => policy);
      }
    });
  }
  function toggle(key: "allowed" | "outsideAgents") {
    if (!policy) return;
    policy[key] = !policy[key];
    const on = policy[key];
    savePolicy(key === "allowed"
      ? on ? "People may make a booking link again." : "Booking links are off for everyone. Every booking page and offer of times stops working."
      : on ? "Outside agents may book through the API." : "Outside agents can no longer book through the API.");
  }

  let sigError = $state("");
  async function saveTemplate() {
    if (!sig || template === sig.template) return;
    sigError = "";
    try {
      sig = await api.signatureTemplate(template);
      template = sig.template;
      announce("The signature for everyone is saved.");
    } catch (err) {
      sigError = (err as ApiError).message;
    }
  }
  const preview = $derived(sig ? renderSignature(template, { name: sig.name || sig.accountName, role: sig.role, phone: sig.phone, email: sig.email, booking: sig.booking ?? "" }) : "");
  const forbidden = $derived(error?.status === 403);
</script>

{#snippet unloaded()}
  <States title="This part did not load" text="Fluyo may have been updated since this tab opened, or the connection dropped. Try again to load the current version."
    art="unplugged" error={new ApiError(0, "This part did not load.", "")} onretry={() => location.reload()} />
{/snippet}

<div class="column wide">
  <header class="head">
    <div class="title">
      <h1 class="t-display-xl page-title">Admin</h1>
      <p class="muted">Settings for everyone. Only admins see this page; each person’s own choices stay under Settings.</p>
    </div>
    {#if policy}<span class="badge t-caption"><Icon name="admin" />You are an admin</span>{/if}
  </header>

  {#if forbidden}
    <States title="Only an admin can change this" text="Ask the person who runs Fluyo for your organisation. Your own settings are under Settings." action="Your settings" href="/settings/signature" />
  {:else if error}
    <States title="The settings for everyone did not load" text="Fluyo could not reach the server. Try again in a moment." {error} onretry={load} action="Back to Inbox" href="/" />
  {:else if !policy}
    <Skeleton label="Loading the settings for everyone" />
  {:else}
    <nav aria-label="On this page" class="jump">
      <a href="#adm-cal" class="jump-link press focus">Calendar</a>
      <a href="#adm-book" class="jump-link press focus">Booking links</a>
      <a href="#adm-style" class="jump-link press focus">Booking page look</a>
      <a href="#adm-sig" class="jump-link press focus">Signature for everyone</a>
      <a href="#adm-drive" class="jump-link press focus">Drive</a>
      <a href="#adm-docs" class="jump-link press focus">Documents</a>
    </nav>

    <!-- The calendar settings for everyone load as a chunk of their own. -->
    {#await import("../components/OrgCalendarEditor.svelte") then m}<m.default />{:catch}{@render unloaded()}{/await}

    <section id="adm-book" aria-labelledby="adm-book-h" class="card section">
      <div class="section-head">
        <span class="mark" aria-hidden="true"><Icon name="link" /></span>
        <span class="section-text"><h2 id="adm-book-h" class="t-display-s strong">Booking links</h2><span class="muted t-small">Whether people may hand out a booking link, and the limits every link keeps to.</span></span>
      </div>
      <div class="grid">
        <div class="rows">
          <div class="switch-row">
            <span class="row-text"><span class="t-ui">People may make a booking link</span><span class="muted t-small">Each person sets their own hours under Settings › Booking link</span></span>
            <button type="button" role="switch" aria-checked={policy.allowed} aria-label="People may make a booking link" class="switch press focus" class:checked={policy.allowed} onclick={() => toggle("allowed")} data-testid="policy-allowed"><span class="knob"></span></button>
          </div>
          <div class="switch-row">
            <span class="row-text"><span class="t-ui">Outside agents may book through the API</span><span class="muted t-small">An assistant of another company can book a time within the same hours and limits. The booking shows which agent made it.</span></span>
            <button type="button" role="switch" aria-checked={policy.outsideAgents} aria-label="Outside agents may book through the API" class="switch press focus" class:checked={policy.outsideAgents} onclick={() => toggle("outsideAgents")} data-testid="policy-agents"><span class="knob"></span></button>
          </div>
        </div>
        <div class="pairs">
          <label class="field"><span class="label t-small">Longest booking window</span>
            <select bind:value={policy.maxAheadDays} class="input focus" onchange={() => savePolicy(`No booking link reaches more than ${aheadLabel(policy?.maxAheadDays ?? 0)} ahead.`)} data-testid="policy-ahead">
              {#each choices([14, 28, 56], policy.maxAheadDays) as d (d)}<option value={d}>{aheadLabel(d)}</option>{/each}
            </select></label>
          <label class="field"><span class="label t-small">Shortest notice</span>
            <select bind:value={policy.minNoticeMinutes} class="input focus" onchange={() => savePolicy(policy?.minNoticeMinutes ? `Every booking link asks at least ${noticeLabel(policy.minNoticeMinutes)} notice.` : "Each person sets their own notice.")} data-testid="policy-notice">
              {#each choices([0, 60, 240, 1440], policy.minNoticeMinutes) as m (m)}<option value={m}>{m ? noticeLabel(m) : "No minimum"}</option>{/each}
            </select></label>
          <p class="span muted t-small">A person can choose a shorter window or longer notice for their own link, never past these.</p>
        </div>
      </div>
      {#if saveError}<p class="error t-small" role="alert">Not saved. {saveError}</p>{/if}
    </section>

    <!-- The look of the booking pages loads as a chunk of its own. -->
    {#await import("../components/PageStyleEditor.svelte") then m}<m.default mode="org" name={sig ? sig.name || sig.accountName || "You" : "You"} />{:catch}{@render unloaded()}{/await}

    <section id="adm-sig" aria-labelledby="adm-sig-h" class="card section">
      <div class="section-head">
        <span class="mark" aria-hidden="true"><Icon name="signature" /></span>
        <span class="section-text"><h2 id="adm-sig-h" class="t-display-s strong">Signature for everyone</h2><span class="muted t-small">One signature for all mail, from the web, the command line and agents.</span></span>
      </div>
      <div class="grid">
        <div class="field">
          <label for="adm-tpl" class="label t-small">Template</label>
          <textarea id="adm-tpl" rows="4" class="tpl mono focus" bind:value={template} onchange={saveTemplate} disabled={!sig} data-testid="admin-template"></textarea>
          <span class="links t-small">
            <a href="/admin/signature" onclick={(e) => nav(e, "/admin/signature")} class="focus">Edit the plain text in full</a>
            <a href="/admin/signature" onclick={(e) => nav(e, "/admin/signature")} class="focus">Edit the HTML signature</a>
          </span>
          {#if sigError}<p class="error t-small" role="alert">Not saved. {sigError}</p>{/if}
        </div>
        <div class="field">
          <span class="label t-small">As {sig ? sig.name || sig.accountName || sig.email : "you"}</span>
          <div class="sig t-small" data-testid="admin-signature-preview">{preview || "No signature: every line has a field left empty, or no template is set."}</div>
          <span class="muted t-small">Each person still fills in their own details and switches under Settings › Signature.</span>
        </div>
      </div>
    </section>

    <!-- The drive's folders, leavers and locks load as a chunk of their own. -->
    {#await import("../components/DriveAdmin.svelte") then m}<m.default />{:catch}{@render unloaded()}{/await}

    <!-- Where Office files open for everyone loads as a chunk of its own. -->
    {#await import("../components/DocumentsAdmin.svelte") then m}<m.default />{:catch}{@render unloaded()}{/await}

    <p class="muted t-small">Changes apply to everyone at once. Every change is in your audit log.</p>
  {/if}
</div>

<style>
  .wide { max-width: var(--decide-max); }
  .head { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: var(--space-4) var(--space-6); }
  .title { display: flex; flex-direction: column; gap: var(--space-1); flex: 1 1 var(--header-text-basis); min-width: 0; }
  .badge { display: inline-flex; align-items: center; gap: var(--space-1); min-height: var(--space-6); padding: 0 var(--space-3); border-radius: var(--radius-pill); background: var(--surface-chip); color: var(--ink-2); font-weight: var(--ui-weight); white-space: nowrap; }
  .jump { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .jump-link { display: inline-flex; align-items: center; min-height: var(--control-m); padding: 0 var(--space-4); border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); color: var(--ink); text-decoration: none; font-size: var(--small-size); font-weight: var(--ui-weight); }
  .section { padding: var(--space-6) var(--space-7); display: flex; flex-direction: column; gap: var(--space-5); scroll-margin-top: var(--space-6); }
  .section-head { display: flex; gap: var(--space-3); align-items: flex-start; }
  .section-text { display: flex; flex-direction: column; gap: var(--space-1); }
  .mark { width: var(--control-m); height: var(--control-m); flex: none; border-radius: var(--radius-input); display: flex; align-items: center; justify-content: center; background: var(--accent-tint); color: var(--accent-ink); }
  .strong { margin: 0; font-weight: var(--ui-weight); }
  .grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(var(--decide-col-min), 100%), 1fr)); gap: var(--space-5) var(--space-7); align-items: start; }
  .rows { display: flex; flex-direction: column; }
  .switch-row { display: flex; align-items: center; gap: var(--space-3); min-height: var(--space-14); padding: var(--space-3) 0; box-sizing: border-box; border-bottom: var(--hairline) solid var(--divider); }
  .switch-row:last-child { border-bottom: 0; }
  .row-text { display: flex; flex-direction: column; flex: 1; min-width: 0; }
  .switch { flex: none; width: var(--tab-pill-w); height: var(--tab-pill-h); padding: calc(var(--hairline) * 3); box-sizing: border-box; display: flex; justify-content: flex-start; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); background: var(--surface-chip); cursor: pointer; }
  .switch.checked { justify-content: flex-end; border-color: var(--accent); background: var(--accent); }
  .knob { width: var(--space-5); height: var(--space-5); border-radius: 50%; background: var(--surface); box-shadow: var(--shadow-raised); }
  .checked .knob { background: var(--on-accent); }
  .pairs { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--space-4); align-items: end; }
  .span { grid-column: 1 / -1; }
  .field { display: flex; flex-direction: column; gap: var(--space-2); min-width: 0; }
  .label { font-weight: var(--ui-weight); color: var(--label); }
  .input { min-height: var(--control-l); padding: 0 var(--space-3); box-sizing: border-box; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); background: var(--surface); font: inherit; font-size: var(--body-size); color: var(--ink); width: 100%; }
  .tpl { width: 100%; box-sizing: border-box; padding: var(--space-3); resize: vertical; line-height: 1.7; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); background: var(--surface); color: var(--ink); }
  .links { display: flex; flex-wrap: wrap; gap: var(--space-2) var(--space-4); }
  .sig { padding: var(--space-4); border-radius: var(--radius-input); background: var(--ground); color: var(--ink-2); white-space: pre-line; }
  .error { margin: 0; color: var(--status-error-fg); }
  a { color: var(--accent); }
  p { margin: 0; }
</style>
