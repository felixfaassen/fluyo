<script lang="ts">
  import type { Folder } from "../lib/api";
  import { moveTargets } from "../lib/manage";
  import { folders } from "../lib/state.svelte";
  import Icon from "./Icon.svelte";

  // The Move to menu: the Inbox and the Archive, then every folder made in any mail client.
  let { onpick, start = false }: { onpick: (f: Folder) => void; start?: boolean } = $props();
  const t = $derived(moveTargets(folders.items));
</script>

<div class="menu card" class:menu-start={start} role="menu" aria-label="Move to">
  <span class="menu-title t-small" role="presentation">Move to</span>
  {#each t.places as f (f.id)}
    <button type="button" role="menuitem" class="menu-item row-hover focus" onclick={() => onpick(f)}><Icon name={f.role === "inbox" ? "inbox" : "archive"} />{f.name}</button>
  {/each}
  {#if t.folders.length}
    <span class="menu-line" role="separator"></span>
    <span class="menu-title t-small" role="presentation">Folders</span>
    {#each t.folders as f (f.id)}
      <button type="button" role="menuitem" class="menu-item row-hover focus" onclick={() => onpick(f)}><Icon name="folder" /><span class="ellipsis">{f.name}</span></button>
    {/each}
  {/if}
  <span class="menu-note t-small muted" role="presentation">Folders you made in another mail app show here too.</span>
</div>
