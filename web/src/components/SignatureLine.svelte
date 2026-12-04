<script lang="ts">
  import { untrack } from "svelte";
  import { api } from "../lib/api";
  import { go } from "../lib/state.svelte";

  // The signature under New message and the reply field (canvas row 8): read-only, as the server adds
  // it once when the message is sent. Nothing shows while it loads, when it fails, or when there is none.
  let text = $state("");
  $effect(() => untrack(() => void api.signature().then((s) => (text = s.signature), () => {})));
  function open(e: MouseEvent) {
    if (e.metaKey || e.ctrlKey || e.shiftKey) return;
    e.preventDefault();
    go("/settings/signature");
  }
</script>

{#if text}
  <div class="sig t-small" data-testid="signature-line">
    <span class="text">{text}</span>
    <span class="muted">Added when you send · <a href="/settings/signature" onclick={open} class="focus">Your details</a></span>
  </div>
{/if}

<style>
  .sig {
    display: flex; flex-direction: column; gap: var(--space-1);
    padding: var(--space-3) var(--space-2) 0; border-top: var(--hairline) dashed var(--border-dashed);
  }
  .text { white-space: pre-line; color: var(--ink-2); }
  a { color: var(--accent); }
</style>
