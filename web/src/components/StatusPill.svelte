<script lang="ts">
  import Icon from "./Icon.svelte";

  // The state a conversation carries, in a pale tint with dark text: one per row or message.
  let { kind }: { kind: "toreply" | "keep" } = $props();
  const label = { toreply: "To reply", keep: "Keep" };
</script>

<span class="pill t-caption {kind}"><Icon name={kind} />{label[kind]}</span>

<style>
  .pill {
    display: inline-flex; align-items: center; gap: var(--space-1); flex: none;
    padding: var(--hairline) var(--space-2); border-radius: var(--radius-pill); white-space: nowrap;
  }
  .toreply { background: var(--status-reply-bg); color: var(--status-reply-fg); }
  .keep { background: var(--status-keep-bg); color: var(--status-keep-fg); }
</style>
