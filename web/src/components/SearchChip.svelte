<script lang="ts">
  import { go } from "../lib/state.svelte";
  import Icon from "./Icon.svelte";

  // The way into search from a page head, as / is: the results page opens with its field focused.
  // Phones use the magnifier in the top bar instead.
</script>

<a href="/search" class="chip t-small press focus desktop-only" aria-label="Search all mail" aria-keyshortcuts="/" onclick={(e) => { e.preventDefault(); go("/search"); }}>
  <Icon name="search" />Search<kbd class="key t-caption" aria-hidden="true">/</kbd>
</a>

<style>
  .chip {
    flex: none; display: inline-flex; align-items: center; gap: var(--space-2); padding: var(--space-1);
    border: var(--hairline) solid transparent; border-radius: var(--radius-input); color: var(--ink-2); text-decoration: none;
  }
  .chip .key { border-radius: var(--radius-pill); }
</style>
