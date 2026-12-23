<script lang="ts">
  import { modal } from "../lib/modal";
  import { untrack } from "svelte";
  import { api, type Contact } from "../lib/api";
  import { isAddress } from "../lib/compose";
  import { lines } from "../lib/contacts";
  import { announce, handle } from "../lib/state.svelte";
  import Icon from "./Icon.svelte";

  // New contact and Edit (Calendar canvas row 4): a name, the company, addresses and numbers, one per line.
  let { contact = null, onclose, onsaved }: { contact?: Contact | null; onclose: () => void; onsaved: (c: Contact) => void } = $props();

  const was = untrack(() => contact);
  let name = $state(was?.name ?? "");
  let organization = $state(was?.organization ?? "");
  let emails = $state((was?.emails ?? []).join("\n"));
  let phones = $state((was?.phones ?? []).join("\n"));
  let saving = $state(false);
  let problem = $state("");
  let first = $state<HTMLInputElement>();
  $effect(() => first?.focus());

  async function save() {
    const f = { name: name.trim(), organization: organization.trim(), emails: lines(emails), phones: lines(phones) };
    if (!f.name) return void (problem = "Give the contact a name.");
    const wrong = f.emails.find((e) => !isAddress(e));
    if (wrong) return void (problem = `“${wrong}” is not a mail address. Correct it or remove it.`);
    [problem, saving] = ["", true];
    try {
      const c = was ? await api.updateContact(was.id, f) : await api.createContact(f);
      announce(was ? "Saved." : `${c.name} is in your contacts.`);
      onsaved(c);
    } catch (err) {
      handle(err);
      problem = "Not saved. Fluyo could not reach your address book; try again in a moment.";
    } finally {
      saving = false;
    }
  }
</script>

<svelte:window onkeydown={(e) => e.key === "Escape" && onclose()} />

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="scrim" onclick={(e) => e.target === e.currentTarget && onclose()}>
  <div role="dialog" aria-modal="true" use:modal aria-labelledby="ct-dialog-h" class="dialog card pop-in" data-testid="contact-dialog">
  <form class="form" onsubmit={(e) => { e.preventDefault(); void save(); }}>
    <div class="top">
      <h2 id="ct-dialog-h" class="t-display-s">{was ? `Edit ${was.name}` : "New contact"}</h2>
      <button type="button" class="icon-btn press focus" aria-label="Close" onclick={onclose}><Icon name="close" class="icon-m" /></button>
    </div>
    <label class="t-small label" for="ct-name-in">Name</label>
    <input id="ct-name-in" bind:this={first} bind:value={name} class="input focus" autocomplete="off" />
    <label class="t-small label" for="ct-org">Company</label>
    <input id="ct-org" bind:value={organization} class="input focus" autocomplete="off" />
    <label class="t-small label" for="ct-emails">Mail addresses, one per line</label>
    <textarea id="ct-emails" bind:value={emails} rows="2" class="input area focus"></textarea>
    <label class="t-small label" for="ct-phones">Phone numbers, one per line</label>
    <textarea id="ct-phones" bind:value={phones} rows="2" class="input area focus"></textarea>
    {#if problem}<p class="problem t-small" role="alert">{problem}</p>{/if}
    <div class="foot">
      <button type="button" class="btn btn-l press focus" onclick={onclose}>Cancel</button>
      <button type="submit" class="btn btn-primary btn-l press focus" disabled={saving}><Icon name="check" />{was ? "Save changes" : "Add contact"}</button>
    </div>
  </form>
  </div>
</div>

<style>
  .scrim { position: fixed; inset: 0; z-index: 8; display: flex; align-items: flex-start; justify-content: center; padding: var(--space-16) var(--space-4); background: var(--scrim); overflow-y: auto; }
  .dialog { width: 100%; max-width: var(--today-max); display: flex; flex-direction: column; gap: var(--space-2); padding: var(--space-7) var(--space-8); box-shadow: var(--shadow-dialog); }
  .form { display: flex; flex-direction: column; gap: var(--space-2); }
  .top { display: flex; align-items: center; justify-content: space-between; gap: var(--space-3); margin-bottom: var(--space-2); }
  .icon-btn { display: flex; align-items: center; justify-content: center; width: var(--control-l); height: var(--control-l); padding: 0; border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: var(--ink); cursor: pointer; }
  .label { margin-top: var(--space-2); color: var(--label); font-weight: var(--body-strong-weight); }
  .input { min-height: var(--control-l); padding: 0 var(--space-3); border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); background: var(--surface); color: var(--ink); font: inherit; outline: none; }
  .area { padding: var(--space-2) var(--space-3); resize: vertical; line-height: var(--body-line); }
  .problem { padding: var(--space-2) var(--space-4); border-radius: var(--radius-row); background: var(--status-error-bg); color: var(--status-error-fg); }
  .foot { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: var(--space-2); padding-top: var(--space-4); }
</style>
