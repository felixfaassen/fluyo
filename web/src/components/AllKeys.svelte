<script lang="ts">
  import { keySheet } from "../lib/state.svelte";

  // The "All keys" link on a list page: opens the key sheet, as ? does. Phones have no keys to show.
</script>

<button type="button" class="all t-small press focus desktop-only" aria-keyshortcuts="?" onclick={() => (keySheet.open = true)}>
  <kbd class="key t-caption" aria-hidden="true">?</kbd>All keys
</button>

<style>
  .all {
    flex: none; display: inline-flex; align-items: center; gap: var(--space-2); margin-left: auto; padding: var(--space-1);
    border: var(--hairline) solid transparent; border-radius: var(--radius-input); background: transparent; color: var(--ink-2); cursor: pointer;
  }
  .all .key { border-radius: var(--radius-pill); }
</style>
