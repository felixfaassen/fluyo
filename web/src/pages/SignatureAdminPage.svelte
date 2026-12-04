<script lang="ts">
  import { untrack } from "svelte";
  import Icon from "../components/Icon.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { api, type ApiError, type Signature } from "../lib/api";
  import { renderSignature, signatureFields } from "../lib/signature";
  import { announce, go } from "../lib/state.svelte";

  // The signature for everyone, canvas row 8: one plain-text template with fields, a live preview with
  // the admin's own details. The server refuses anyone but an admin (403).
  let s = $state<Signature | null>(null);
  let error = $state<ApiError | null>(null);
  let template = $state("");
  let saving = $state(false);
  let area = $state<HTMLTextAreaElement>();
  function load() {
    error = null;
    api.signature().then((v) => { s = v; template = v.template; }, (e) => (error = e));
  }
  $effect(() => untrack(load));
  const preview = $derived(s ? renderSignature(template, { name: s.name, role: s.role, phone: s.phone, email: s.email }) : "");

  // Puts {field} where the cursor is, as the canvas's Insert a field buttons do.
  function insert(f: string) {
    const at = area?.selectionStart ?? template.length;
    template = `${template.slice(0, at)}{${f}}${template.slice(area?.selectionEnd ?? at)}`;
    requestAnimationFrame(() => { area?.focus(); area?.setSelectionRange(at + f.length + 2, at + f.length + 2); });
  }
  async function save() {
    saving = true;
    error = null;
    try {
      s = await api.signatureTemplate(template);
      template = s.template;
      announce("The signature for everyone is saved.");
    } catch (err) {
      error = err as ApiError;
    } finally {
      saving = false;
    }
  }
  function back(e: MouseEvent) {
    if (e.metaKey || e.ctrlKey || e.shiftKey) return;
    e.preventDefault();
    go("/settings/signature");
  }
  const label = (f: string) => f[0].toUpperCase() + f.slice(1);
</script>

<div class="column wide">
  <nav aria-label="Breadcrumb" class="t-small muted"><a href="/settings/signature" onclick={back} class="focus">Settings</a> · Signature for everyone</nav>
  <header class="head">
    <div class="title">
      <h1 class="t-display-xl page-title">Signature</h1>
      <p class="muted">One signature for everyone. Fluyo adds it when mail is sent, from the web, the command line and Alma.</p>
    </div>
    {#if s?.admin}<button type="button" class="btn btn-primary btn-l press focus" disabled={saving} onclick={save}><Icon name="check" />{saving ? "Saving" : "Save for everyone"}</button>{/if}
  </header>

  {#if error && !s}
    <States title="The signature did not load" text="Fluyo could not reach the server. Try again in a moment." {error} onretry={load} action="Back to Inbox" href="/" />
  {:else if !s}
    <Skeleton label="Loading the signature" />
  {:else if !s.admin}
    <States title="Only an admin can change this" text="Ask the person who runs Fluyo for your organisation. Your own details are on Your signature." action="Your signature" href="/settings/signature" />
  {:else}
    <div class="two">
      <section aria-labelledby="tpl-h" class="card box">
        <div><h2 id="tpl-h" class="t-ui strong"><label for="tpl">Template</label></h2><p class="muted t-small">Plain text. A field in braces fills in from each person's details.</p></div>
        <textarea id="tpl" rows="6" class="tpl mono focus" bind:value={template} bind:this={area} data-testid="signature-template"></textarea>
        <div class="insert"><span class="muted t-small">Insert a field</span>
          {#each signatureFields as f (f)}<button type="button" class="btn btn-ghost btn-s press focus chip" onclick={() => insert(f)}>{label(f)}</button>{/each}
        </div>
        <p class="note muted t-small">A line with an empty field is left out, so give a field someone may not have a line of its own. New messages, replies and forwards all get the signature, once.</p>
        {#if error}<p class="error t-small" role="alert">Not saved. {error.message}</p>{/if}
      </section>
      <section aria-labelledby="prev-h" class="card box">
        <h2 id="prev-h" class="t-ui strong">Preview, with your details</h2>
        <div class="mail">
          <span>Hi Ruben,</span>
          <span>The agenda follows on Thursday morning.</span>
          {#if preview}<span class="sig t-small" data-testid="signature-preview">{preview}</span>{/if}
        </div>
        <p class="muted t-small">The preview fills in as you type. It is sent as plain text under the usual “-- ” line.</p>
      </section>
    </div>
    <p class="muted t-small">Only Fluyo admins can change this. Every change is in your audit log.</p>
  {/if}
</div>

<style>
  .wide { max-width: var(--decide-max); }
  .head { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: var(--space-4) var(--space-5); }
  .title { display: flex; flex-direction: column; gap: var(--space-1); flex: 1 1 var(--header-text-basis); min-width: 0; }
  .two { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(var(--decide-col-min), 100%), 1fr)); gap: var(--space-4); align-items: start; }
  .box { display: flex; flex-direction: column; gap: var(--space-4); padding: var(--space-5); }
  .strong { margin: 0; font-weight: var(--ui-weight); }
  .tpl {
    width: 100%; box-sizing: border-box; padding: var(--space-3); resize: vertical; line-height: 1.7;
    border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); background: var(--surface); color: var(--ink);
  }
  .insert { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .chip { border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); }
  .note { padding-top: var(--space-3); border-top: var(--hairline) solid var(--divider); }
  .mail { display: flex; flex-direction: column; gap: var(--space-3); padding: var(--space-5); border-radius: var(--radius-input); background: var(--ground); }
  .sig { padding-top: var(--space-3); border-top: var(--hairline) dashed var(--border-dashed); color: var(--ink-2); white-space: pre-line; }
  .error { color: var(--status-error-fg); }
  a { color: var(--ink-2); }
  p { margin: 0; }
</style>
