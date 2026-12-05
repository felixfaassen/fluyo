<script lang="ts">
  import { untrack } from "svelte";
  import Icon from "../components/Icon.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { api, type ApiError, type Signature } from "../lib/api";
  import { renderSignature } from "../lib/signature";
  import { announce, nav } from "../lib/state.svelte";

  // Your signature, canvas row 8: the admin sets the template for everyone, each person fills in
  // their own fields. A field left empty leaves its line out.
  let { onlogout }: { onlogout: () => void } = $props();
  let s = $state<Signature | null>(null);
  let error = $state<ApiError | null>(null);
  let name = $state(""), role = $state(""), phone = $state("");
  let saving = $state(false);
  function load() {
    error = null;
    api.signature().then((v) => { s = v; ({ name, role, phone } = v); }, (e) => (error = e));
  }
  $effect(() => untrack(load));

  // The preview fills in as you type, as the server will: a line with an empty field drops out.
  const preview = $derived(s ? renderSignature(s.template, { name: name || s.accountName, role, phone, email: s.email }) : "");

  async function save(e: SubmitEvent) {
    e.preventDefault();
    saving = true;
    error = null;
    try {
      s = await api.signatureFields({ name, role, phone });
      announce("Your details are saved.");
    } catch (err) {
      error = err as ApiError;
    } finally {
      saving = false;
    }
  }
</script>

<div class="column">
  <header class="title">
    <h1 class="t-display-xl page-title">Your signature</h1>
    <p class="muted">Your organisation sets the signature for everyone. You fill in your own details.</p>
  </header>

  {#if error && !s}
    <States title="Your signature did not load" text="Fluyo could not reach the server. Try again in a moment." {error} onretry={load} action="Back to Inbox" href="/" />
  {:else if !s}
    <Skeleton label="Loading your signature" />
  {:else}
    <section aria-labelledby="sig-h" class="card box">
      <h2 id="sig-h" class="t-ui strong">How it looks under your mail</h2>
      {#if preview}
        <p class="preview t-small" data-testid="signature-preview">{preview}</p>
      {:else}
        <p class="muted t-small">{s.template ? "Every line of the signature has a field you left empty, so nothing is added." : "No signature is set for everyone yet, so nothing is added to your mail."}</p>
      {/if}
      {#if s.template && !phone.trim() && s.template.includes("{phone}")}<p class="muted t-small">Your phone is empty, so its line is left out.</p>{/if}
    </section>

    <form class="card box" aria-labelledby="det-h" onsubmit={save}>
      <div><h2 id="det-h" class="t-ui strong">Your details</h2><p class="muted t-small">Leave a detail empty to leave its line out.</p></div>
      <div class="grid">
        <label class="field t-small">Name<input type="text" maxlength="200" bind:value={name} placeholder={s.accountName} class="input focus" /></label>
        <label class="field t-small">Role<input type="text" maxlength="200" bind:value={role} class="input focus" /></label>
        <label class="field t-small">Phone<input type="tel" maxlength="200" bind:value={phone} placeholder="Not filled in" class="input focus" /></label>
        <div class="field t-small"><span>Email</span><span class="input fixed">{s.email}</span></div>
      </div>
      {#if error}<p class="error t-small" role="alert">Not saved. {error.message}</p>{/if}
      <div class="actions">
        <button type="submit" class="btn btn-primary btn-l press focus" disabled={saving}><Icon name="check" />{saving ? "Saving" : "Save your details"}</button>
        <span class="muted t-small">Name and email start from your account.</span>
      </div>
    </form>

    <p class="muted t-small">Writing from Thunderbird or Outlook? Paste the same signature there; <span class="mono">fluyo signature show</span> prints it.
      {#if s.admin}<a href="/settings/signature/everyone" onclick={(e) => nav(e, "/settings/signature/everyone")} class="focus">Change the signature for everyone</a>{/if}</p>
  {/if}
  <!-- The avatar opens this page on phone, so Sign out shows here whatever the page's state. -->
  <p class="phone-only"><button type="button" class="btn btn-ghost btn-l press focus" onclick={onlogout}>Sign out</button></p>
</div>

<style>
  .title { display: flex; flex-direction: column; gap: var(--space-1); }
  .box { display: flex; flex-direction: column; gap: var(--space-4); padding: var(--space-5); }
  .strong { margin: 0; font-weight: var(--ui-weight); }
  .preview { margin: 0; padding: var(--space-4) var(--space-5); border-radius: var(--radius-input); background: var(--ground); color: var(--ink-2); white-space: pre-line; }
  .grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(var(--step-basis), 100%), 1fr)); gap: var(--space-4); }
  .field { display: flex; flex-direction: column; gap: var(--space-1); font-weight: var(--ui-weight); color: var(--ink-2); }
  .input {
    min-height: var(--control-l); padding: 0 var(--space-3); box-sizing: border-box; display: flex; align-items: center;
    border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input);
    background: var(--surface); font: inherit; font-size: var(--body-size); font-weight: normal; color: var(--ink);
  }
  .fixed { border-color: transparent; background: var(--ground); color: var(--ink-2); }
  .actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
  .error { margin: 0; color: var(--status-error-fg); }
  a { color: var(--accent); }
  p { margin: 0; }
</style>
