<script lang="ts">
  import { tick } from "svelte";
  import { join, type Item } from "../lib/drive";
  import { ignored } from "../lib/keys";
  import DrivePreview from "./DrivePreview.svelte";
  import Icon from "./Icon.svelte";

  // Drive canvas row 1, the preview as a lightbox: the file over the dimmed list, ← → through the
  // files of the folder, full screen with the button or F, Esc or a click outside closes. The file
  // itself is DrivePreview, so what the preview shows grows inside the frame.
  let { files, name, path, where, who, onstep, onclose }: {
    files: Item[]; name: string; path: string; where: string; who: (account: string) => string;
    onstep: (name: string) => void; onclose: () => void;
  } = $props();

  let full = $state(false);
  let box = $state<HTMLDivElement>();
  const at = $derived(files.findIndex((f) => f.name === name));
  const item = $derived(files[at]);

  // Focus moves into the lightbox and back to what opened it.
  $effect(() => {
    const back = document.activeElement as HTMLElement | null;
    void tick().then(() => box?.focus());
    return () => back?.focus?.();
  });

  function step(by: number) {
    if (files.length < 2) return;
    onstep(files[(at + by + files.length) % files.length].name);
  }
  function key(e: KeyboardEvent) {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      onclose();
    } else if (ignored(e)) {
      return;
    } else if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
      e.preventDefault();
      step(e.key === "ArrowLeft" ? -1 : 1);
    } else if (e.key === "f" || e.key === "F") {
      e.preventDefault();
      full = !full;
    }
  }
</script>

<svelte:window onkeydown={key} />

{#if item}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="scrim lightbox" class:full onclick={(e) => e.target === e.currentTarget && onclose()} data-testid="drive-lightbox">
    <div bind:this={box} role="dialog" aria-modal="true" aria-labelledby="lb-h" tabindex="-1" class="box card pop-in" data-full={full ? "" : undefined}>
      <div class="head">
        <span class="title"><span class="label t-small">{at + 1} of {files.length} in {where}</span><h2 id="lb-h" class="name">{item.name}</h2></span>
        <span class="tools">
          {#if files.length > 1}
            <button type="button" class="icon-btn press focus" aria-label="Previous file" aria-keyshortcuts="ArrowLeft" onclick={() => step(-1)}><Icon name="prev" /></button>
            <button type="button" class="icon-btn press focus" aria-label="Next file" aria-keyshortcuts="ArrowRight" onclick={() => step(1)}><Icon name="next" /></button>
          {/if}
          <button type="button" class="icon-btn press focus desktop-only" aria-label={full ? "Leave full screen" : "Full screen"} aria-pressed={full} aria-keyshortcuts="F"
            onclick={() => (full = !full)} data-testid="lightbox-full"><Icon name={full ? "minimize" : "maximize"} /></button>
          <button type="button" class="icon-btn press focus" aria-label="Close the preview" aria-keyshortcuts="Escape" onclick={onclose}><Icon name="close" /></button>
        </span>
      </div>
      {#key item.name}
        <DrivePreview {item} path={join(path, item.name)} {where} {who} />
      {/key}
      <span class="keys t-caption muted desktop-only"><kbd class="key">←</kbd><kbd class="key">→</kbd>other files<kbd class="key">F</kbd>full screen<kbd class="key">Esc</kbd>to close</span>
    </div>
  </div>
{/if}

<style>
  .scrim { position: fixed; inset: 0; z-index: 8; display: flex; align-items: stretch; justify-content: center; padding: var(--space-8); background: var(--scrim); }
  .box { width: 100%; max-width: var(--decide-max); box-sizing: border-box; display: flex; flex-direction: column; gap: var(--space-4); padding: var(--space-6); box-shadow: var(--shadow-dialog); outline: none; }
  .full { padding: 0; }
  .full .box { max-width: none; border-radius: 0; border: 0; }
  .head { display: flex; align-items: flex-start; gap: var(--space-3); }
  .title { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: var(--space-1); }
  .label { font-weight: var(--ui-weight); color: var(--label); }
  .name { margin: 0; font-size: var(--ui-size); font-weight: var(--body-strong-weight); overflow-wrap: anywhere; }
  .tools { display: flex; gap: var(--space-1); }
  .icon-btn { width: var(--control-m); height: var(--control-m); padding: 0; display: flex; align-items: center; justify-content: center; border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: var(--ink-2); cursor: pointer; }
  .icon-btn:hover { background: var(--ground); }
  .keys { display: flex; align-items: center; gap: var(--space-2); }
</style>
