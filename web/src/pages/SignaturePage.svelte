<script lang="ts">
  import { untrack } from "svelte";
  import Icon from "../components/Icon.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { api, type ApiError, type Signature } from "../lib/api";
  import { renderSignature } from "../lib/signature";
  import { announce, nav } from "../lib/state.svelte";

  // Your signature, Mail canvas row 8: the admin sets the template for everyone, each person fills in
  // their own fields. A field left empty leaves its line out.
  let { onlogout }: { onlogout: () => void } = $props();
  let s = $state<Signature | null>(null);
  let error = $state<ApiError | null>(null);
  let name = $state(""), role = $state(""), phone = $state("");
  let addToNew = $state(true), addToReplies = $state(true);
  let saving = $state(false);
  function load() {
    error = null;
    api.signature().then((v) => { s = v; ({ name, role, phone } = v); addToNew = v.addToNew !== false; addToReplies = v.addToReplies !== false; }, (e) => (error = e));
  }
  $effect(() => untrack(load));

  // The preview fills in as you type, as the server will: a line with an empty field drops out.
  const preview = $derived(s ? renderSignature(s.template, { name: name || s.accountName, role, phone, email: s.email, booking: s.booking ?? "" }) : "");

  // Copies for Outlook, Apple Mail and Thunderbird (Mail canvas row 17): the rendered signature, or its code.
  let copied = $state<"" | "rich" | "code">("");
  async function copy(how: "rich" | "code") {
    const html = s?.signatureHtml ?? "";
    try {
      if (how === "code") await navigator.clipboard.writeText(html);
      else await navigator.clipboard.write([new ClipboardItem({
        "text/html": new Blob([html], { type: "text/html" }),
        "text/plain": new Blob([s?.signature ?? ""], { type: "text/plain" }),
      })]);
      copied = how;
      announce(how === "code" ? "The HTML code is copied." : "Your signature is copied.");
    } catch {
      announce("Your browser did not allow copying. Try again, or use fluyo signature show --html.");
    }
  }

  async function save(e: SubmitEvent) {
    e.preventDefault();
    saving = true;
    error = null;
    try {
      s = await api.signatureFields({ name, role, phone, addToNew, addToReplies });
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
      {#if s.signatureHtml}
        <!-- eslint-disable-next-line svelte/no-at-html-tags -- the server sanitised the signature (#80): safe tags, checked links, no scripts -->
        <div class="html mode-light" data-testid="signature-html">{@html s.signatureHtml}</div>
        <p class="muted t-small">Text-only mail apps get the same lines without the logo and colour.</p>
      {:else if preview}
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
      <fieldset class="when">
        <legend class="t-small strong">When it is added</legend>
        <label class="check"><input type="checkbox" bind:checked={addToNew} class="focus" />Add to new messages</label>
        <label class="check"><input type="checkbox" bind:checked={addToReplies} class="focus" />Add to replies and forwards</label>
        <span class="muted t-small">Under a message you can still remove it, or add it, for that one message.</span>
      </fieldset>
      {#if error}<p class="error t-small" role="alert">Not saved. {error.message}</p>{/if}
      <div class="actions">
        <button type="submit" class="btn btn-primary btn-l press focus" disabled={saving}><Icon name="check" />{saving ? "Saving" : "Save your details"}</button>
        <span class="muted t-small">Name and email start from your account.</span>
      </div>
    </form>

    {#if s.signatureHtml}
      <section aria-labelledby="copy-h" class="card box">
        <div><h2 id="copy-h" class="t-ui strong">Writing from another mail app too?</h2>
          <p class="muted">Mail from Thunderbird or Outlook does not pass through Fluyo's web app, so those apps need the signature themselves. Copy it once and paste it into their signature setting.</p></div>
        <div class="actions">
          <button type="button" class="btn btn-primary btn-l press focus" onclick={() => copy("rich")}><Icon name={copied === "rich" ? "check" : "copy"} />{copied === "rich" ? "Copied" : "Copy for another mail app"}</button>
          <button type="button" class="btn btn-l press focus" onclick={() => copy("code")}>{copied === "code" ? "Code copied" : "Copy the HTML code"}</button>
        </div>
        {#if copied}
          <div class="copied t-small" role="status">
            <span class="strong">Copied, with your details filled in. Paste it into:</span>
            <ul>
              <li><b>Outlook:</b> Settings › Mail › Compose and reply › Signature. Paste into the box and save.</li>
              <li><b>Apple Mail:</b> Settings › Signatures. Paste, then untick “Always match my default message font”.</li>
            </ul>
            <span>Thunderbird wants the code: use <b>Copy the HTML code</b>, then paste it under Account Settings › Signature text with “Use HTML” ticked.</span>
          </div>
        {/if}
        <p class="muted t-small">In a copy the logo is a picture on {location.host}, so some recipients see it only after “load images”. When the signature for everyone changes, copy it again. On the command line, <span class="mono">fluyo signature show --html</span> prints the code.</p>
      </section>
    {/if}

    <p class="muted t-small">{#if !s.signatureHtml}Writing from Thunderbird or Outlook? Paste the same signature there; <span class="mono">fluyo signature show</span> prints it.{/if}
      {#if s.admin}<a href="/admin#adm-sig" onclick={(e) => nav(e, "/admin#adm-sig")} class="focus">Change the signature for everyone on the Admin page</a>{/if}</p>
    <p class="t-small"><a href="/settings/booking" onclick={(e) => nav(e, "/settings/booking")} class="focus" data-testid="booking-settings-link">Your booking link</a>
      <span class="muted">{s.booking ? "On: people pick a time from your free hours." : "Let people pick a time from your free hours."}</span></p>
    <p class="t-small"><a href="/settings/documents" onclick={(e) => nav(e, "/settings/documents")} class="focus" data-testid="opening-settings-link">Opening documents</a>
      <span class="muted">Where Word, Excel and PowerPoint files open: in the browser or in the desktop app.</span></p>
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
  .when { margin: 0; padding: 0; border: 0; display: flex; flex-direction: column; gap: var(--space-2); }
  .when legend { padding: 0; margin-bottom: var(--space-2); color: var(--ink-2); }
  .check { display: flex; align-items: center; gap: var(--space-2); min-height: var(--control-m); }
  .actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
  .error { margin: 0; color: var(--status-error-fg); }
  .html { padding: var(--space-4) var(--space-5); border-radius: var(--radius-input); border: var(--hairline) solid var(--border); background: var(--surface); color: var(--ink); overflow-x: auto; }
  .copied { display: flex; flex-direction: column; gap: var(--space-2); padding: var(--space-4); border-radius: var(--radius-input); background: var(--accent-tint); color: var(--accent-ink); }
  .copied ul { margin: 0; padding-left: var(--space-5); display: flex; flex-direction: column; gap: var(--space-1); }
  a { color: var(--accent); }
  p { margin: 0; }
</style>
