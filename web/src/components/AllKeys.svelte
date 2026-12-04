<script lang="ts">
  import { keySheet } from "../lib/state.svelte";
  import SearchChip from "./SearchChip.svelte";

  // The chips at the right of a list page's head: Search (as /) and All keys (the key sheet, as ?).
  // Phones have no keys to show, and search sits in their top bar.
</script>

<span class="chips desktop-only">
  <SearchChip />
  <button type="button" class="all t-small press focus" aria-keyshortcuts="?" onclick={() => (keySheet.open = true)}>
    <kbd class="key t-caption" aria-hidden="true">?</kbd>All keys
  </button>
</span>

<style>
  .chips { flex: none; display: inline-flex; align-items: center; gap: var(--space-2); margin-left: auto; }
  .all {
    flex: none; display: inline-flex; align-items: center; gap: var(--space-2); padding: var(--space-1);
    border: var(--hairline) solid transparent; border-radius: var(--radius-input); background: transparent; color: var(--ink-2); cursor: pointer;
  }
  .all .key { border-radius: var(--radius-pill); }
</style>
