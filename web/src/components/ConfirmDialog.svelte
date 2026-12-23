<script lang="ts">
  import type { Snippet } from "svelte";
  import { modal } from "../lib/modal";
  import Icon, { type IconName } from "./Icon.svelte";

  // Asks before something undo cannot reverse. Escape and the scrim cancel; focus starts on cancel.
  // children, when given, shows what the question is about below the text.
  let { title, text, confirm, cancel = "Cancel", icon = "trash", busy = false, onconfirm, oncancel, children }: {
    title: string; text: string; confirm: string; cancel?: string; icon?: IconName; busy?: boolean; onconfirm: () => void; oncancel: () => void; children?: Snippet;
  } = $props();
  let keep = $state<HTMLButtonElement>();
  $effect(() => keep?.focus());
</script>

<svelte:window onkeydown={(e) => e.key === "Escape" && oncancel()} />

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="scrim" onclick={(e) => e.target === e.currentTarget && oncancel()}>
  <div role="alertdialog" aria-modal="true" use:modal aria-labelledby="confirm-h" aria-describedby="confirm-t" class="dialog card pop-in">
    <h2 id="confirm-h" class="t-display-m">{title}</h2>
    <p id="confirm-t" class="ink-2">{text}</p>
    {@render children?.()}
    <div class="actions">
      <button type="button" class="btn btn-primary btn-l press focus" disabled={busy} onclick={onconfirm}><Icon name={icon} />{confirm}</button>
      <button type="button" class="btn btn-l press focus" bind:this={keep} onclick={oncancel}>{cancel}</button>
    </div>
  </div>
</div>

<style>
  .scrim {
    position: fixed; inset: 0; z-index: 8; display: flex; align-items: flex-start; justify-content: center;
    padding: var(--space-16) var(--space-6); background: var(--scrim);
  }
  .dialog { width: 100%; max-width: var(--today-max); padding: var(--space-7) var(--space-8); display: flex; flex-direction: column; gap: var(--space-3); box-shadow: var(--shadow-dialog); }
  .ink-2 { color: var(--ink-2); }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); padding-top: var(--space-3); }
</style>
