<script lang="ts">
  import { untrack } from "svelte";
  import { api, type Signature } from "../lib/api";
  import { nav } from "../lib/state.svelte";

  // The signature under New message and the reply field (Mail canvas rows 8 and 17): read-only, as the server
  // adds it once when the message is sent. Nothing shows while it loads, when it fails, or when there is none.
  // sign is the choice for this message only: undefined follows the person's setting for new messages,
  // or for replies and forwards (reply).
  let { reply = false, sign = $bindable() }: { reply?: boolean; sign?: boolean } = $props();
  let s = $state<Signature | null>(null);
  $effect(() => untrack(() => void api.signature().then((v) => (s = v), () => {})));
  const on = $derived(sign ?? (s ? (reply ? s.addToReplies : s.addToNew) !== false : true));
</script>

{#if s?.signatureHtml || s?.signature}
  <div class="sig t-small" data-testid="signature-line">
    {#if on}
      {#if s.signatureHtml}
        <!-- eslint-disable-next-line svelte/no-at-html-tags -- the server sanitised the signature (#80): safe tags, checked links, no scripts -->
        <div class="html mode-light">{@html s.signatureHtml}</div>
      {:else}
        <span class="text">{s.signature}</span>
      {/if}
    {/if}
    <span class="muted">
      {#if on}{s.signatureHtml ? "Added when you send, with a plain-text copy for text-only mail apps" : "Added when you send"}{:else}No signature on this message{/if}
      · <button type="button" class="link focus" onclick={() => (sign = !on)}>{on ? "Remove signature" : "Add signature"}</button>
      · <a href="/settings/signature" onclick={(e) => nav(e, "/settings/signature")} class="focus">Your details</a>
    </span>
  </div>
{/if}

<style>
  .sig {
    display: flex; flex-direction: column; gap: var(--space-1);
    padding: var(--space-3) var(--space-2) 0; border-top: var(--hairline) dashed var(--border-dashed);
  }
  .text { white-space: pre-line; color: var(--ink-2); }
  .html { pointer-events: none; overflow-x: auto; padding: var(--space-2) var(--space-3); border-radius: var(--radius-input); background: var(--surface); color: var(--ink); }
  a, .link { color: var(--accent); }
  .link { padding: 0; border: 0; background: none; font: inherit; text-decoration: underline; cursor: pointer; }
</style>
