<script lang="ts">
  import type { Snippet } from "svelte";
  import type { Address } from "../lib/api";
  import { isAddress, suggest, toAddress } from "../lib/compose";
  import Avatar from "./Avatar.svelte";
  import Icon from "./Icon.svelte";

  // One address field of New message (Mail canvas row 5): the people added as chips, what is typed, and under it
  // the people mailed with who match. ↓ ↑ walk them, ↵ or tab adds one; a comma, ↵ or leaving the field
  // adds what was typed, marked when it is no mail address. Backspace in an empty field takes the last one out.
  let { id, label, list = $bindable(), bad = $bindable(), typed = $bindable(), people, taken, placeholder = "", end, onchange }: {
    id: string; label: string; list: Address[]; bad: string[]; typed: string; people: Address[]; taken: Address[];
    placeholder?: string; end?: Snippet; onchange?: () => void;
  } = $props();

  let active = $state(0);
  let open = $state(false);
  const options = $derived(open ? suggest(typed, people, taken) : []);
  const shown = (a: Address) => a.name || a.email;

  function add(a: Address) {
    if (!list.some((x) => x.email.toLowerCase() === a.email.toLowerCase())) list = [...list, a];
    typed = "";
    active = 0;
    onchange?.();
  }
  /** Adds what was typed: an address as a chip, anything else marked as no mail address. */
  export function commit() {
    const t = typed.trim().replace(/[,;]+$/, "").trim();
    if (!t) return void (typed = "");
    const a = toAddress(t);
    if (isAddress(a.email)) add(a);
    else {
      bad = [...bad, t];
      typed = "";
      onchange?.();
    }
  }
  function key(e: KeyboardEvent) {
    if (e.ctrlKey || e.metaKey || e.altKey) return; // ctrl+↵ sends: the form takes it
    if ((e.key === "ArrowDown" || e.key === "ArrowUp") && options.length) {
      e.preventDefault();
      active = (active + (e.key === "ArrowDown" ? 1 : options.length - 1)) % options.length;
    } else if ((e.key === "Enter" || e.key === "Tab") && options.length) {
      e.preventDefault();
      add(options[active]);
    } else if (e.key === "Enter" || e.key === "," || e.key === ";") {
      if (!typed.trim()) return void (e.key === "Enter" && e.preventDefault());
      e.preventDefault();
      commit();
    } else if (e.key === "Backspace" && !typed) {
      if (bad.length) bad = bad.slice(0, -1);
      else if (list.length) list = list.slice(0, -1);
      else return;
      onchange?.();
    } else if (e.key === "Escape" && options.length) {
      e.stopPropagation(); // closes the list only; the page does not leave
      open = false;
    }
  }
  function remove(a: Address) {
    list = list.filter((x) => x !== a);
    onchange?.();
  }
  /** A marked one goes back in the field, to correct it. */
  function correct(b: string) {
    bad = bad.filter((x) => x !== b);
    typed = b;
    document.getElementById(id)?.focus();
    onchange?.();
  }
</script>

<div class="field t-ui muted">
  <label for={id} class="label">{label}</label>
  {#each list as a (a.email)}
    <button type="button" class="chip press focus" aria-label={`Remove ${shown(a)}`} title={a.email} onclick={() => remove(a)} data-testid="address-chip">
      <Avatar person={shown(a)} size="xs" />{shown(a)}
    </button>
  {/each}
  {#each bad as b (b)}
    <button type="button" class="chip bad press focus" onclick={() => correct(b)} data-testid="bad-address">
      <Icon name="alert" />{b}<span class="sr"> is not a mail address. Correct it</span>
    </button>
  {/each}
  <span class="anchor">
    <input
      {id} type="text" class="input focus" {placeholder} autocomplete="off" spellcheck="false"
      role="combobox" aria-autocomplete="list" aria-expanded={options.length > 0} aria-controls={`${id}-list`}
      aria-activedescendant={options.length ? `${id}-opt-${active}` : undefined}
      bind:value={typed}
      oninput={() => { open = true; active = 0; }}
      onkeydown={key}
      onblur={() => { open = false; commit(); }}
    />
    {#if options.length}
      <ul id={`${id}-list`} role="listbox" aria-label="People you mailed with" class="list" data-testid="suggestions">
        {#each options as a, i (a.email)}
          <!-- svelte-ignore a11y_click_events_have_key_events -->
          <li id={`${id}-opt-${i}`} role="option" aria-selected={i === active} class="option" class:on={i === active}
            onmousedown={(e) => e.preventDefault()} onclick={() => add(a)}>
            <Avatar person={shown(a)} size="s" />
            <span class="who"><span class="name">{shown(a)}</span>{#if a.name}<span class="mail ellipsis">{a.email}</span>{/if}</span>
          </li>
        {/each}
      </ul>
    {/if}
  </span>
  {@render end?.()}
</div>

<style>
  .field { position: relative; display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-3); }
  .label { min-width: var(--space-8); font-weight: var(--ui-weight); }
  .chip {
    display: inline-flex; align-items: center; gap: var(--space-2); padding: var(--space-1) var(--space-3) var(--space-1) var(--space-1);
    border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: var(--surface-chip); color: var(--ink);
    font: inherit; cursor: pointer;
  }
  .bad { padding-left: var(--space-2); border: var(--hairline) dashed var(--status-error-border); background: var(--status-error-bg); color: var(--status-error-fg); font-weight: var(--ui-weight); }
  .anchor { flex: 1 1 calc(var(--space-14) * 2.5); min-width: 0; display: flex; }
  .input {
    flex: 1 1 auto; min-width: 0; min-height: var(--control-s); padding: 0 var(--space-2);
    border: var(--hairline) solid transparent; border-radius: var(--radius-input); background: transparent; color: var(--ink); font: inherit;
  }
  .list {
    position: absolute; top: calc(100% + var(--space-1)); left: var(--space-8); z-index: 20; width: min(var(--picker-width), calc(100% - var(--space-8)));
    margin: 0; padding: var(--space-1); list-style: none; display: flex; flex-direction: column; gap: var(--hairline);
    border: var(--hairline) solid var(--border); border-radius: var(--radius-input); background: var(--surface); box-shadow: var(--shadow-raised);
  }
  .option { display: flex; align-items: center; gap: var(--space-3); min-height: var(--control-l); padding: 0 var(--space-3); border-radius: var(--radius-row); cursor: pointer; }
  .option.on { background: var(--surface-focus); }
  .who { display: flex; flex-direction: column; min-width: 0; line-height: var(--small-line); }
  .name { color: var(--ink); font-weight: var(--ui-weight); }
  .mail { color: var(--muted); font-size: var(--small-size); }
</style>
