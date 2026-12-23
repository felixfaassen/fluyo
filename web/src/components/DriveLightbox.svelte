<script lang="ts">
  import { tick } from "svelte";
  import { join, type Item } from "../lib/drive";
  import { ignored } from "../lib/keys";
  import { modal } from "../lib/modal";
  import DrivePreview from "./DrivePreview.svelte";
  import DriveVersions from "./DriveVersions.svelte";
  import Icon from "./Icon.svelte";

  // Drive canvas row 1, the preview as a lightbox: the file over the dimmed list, ← → through the
  // files of the folder, full screen with the button or F, Esc or a click outside closes. The file
  // itself is DrivePreview, so what the preview shows grows inside the frame. On a phone a swipe steps.
  // Versions in the top bar turns the body to the file's versions (row 2), and back.
  let { files, name, path, where, folder, canWrite, who, editor = false, panel = $bindable("preview"), onstep, onclose, onrestored }: {
    files: Item[]; name: string; path: string; where: string; folder: string; canWrite: boolean; who: (account: string) => string; editor?: boolean;
    panel?: "preview" | "versions"; onstep: (name: string) => void; onclose: () => void; onrestored: () => void;
  } = $props();

  let full = $state(false);
  let box = $state<HTMLDivElement>();
  const at = $derived(files.findIndex((f) => f.name === name));
  const item = $derived(files[at]);

  // Focus moves into the lightbox, and on close to the row of the file shown last; to what opened it
  // when that row is not on the page.
  let shown = "";
  $effect(() => {
    shown = name;
  });
  $effect(() => {
    const back = document.activeElement as HTMLElement | null;
    void tick().then(() => box?.focus());
    return () => {
      // After the close the page behind is no longer inert (modal), so it takes focus again.
      void tick().then(() => {
        const row = document.querySelector<HTMLElement>(`[data-row="${CSS.escape(shown)}"] a.name`);
        (row ?? back)?.focus?.();
      });
    };
  });

  // A swipe across the file steps to the next or the previous one. A PDF and a text file keep their own
  // gestures, and a mostly vertical move is a scroll.
  const swipe = 48;
  let from: { x: number; y: number } | null = null;
  function down(e: PointerEvent) {
    from = e.pointerType === "mouse" || (e.target as Element).closest("pre, iframe, a, button") ? null : { x: e.clientX, y: e.clientY };
  }
  function up(e: PointerEvent) {
    if (!from || asked()) return;
    const dx = e.clientX - from.x, dy = e.clientY - from.y;
    from = null;
    if (Math.abs(dx) >= swipe && Math.abs(dx) > 2 * Math.abs(dy)) step(dx < 0 ? 1 : -1);
  }
  // Keys typed in a PDF stay in its viewer: once the pointer leaves it, the lightbox takes them again.
  function out(e: PointerEvent) {
    if (e.target instanceof HTMLIFrameElement && document.activeElement === e.target) box?.focus();
  }

  function step(by: number) {
    if (files.length < 2) return;
    onstep(files[(at + by + files.length) % files.length].name);
  }
  // A dialog over the lightbox (Restore this version?) takes the keys first.
  const asked = () => !!document.querySelector("[role=alertdialog]");
  function key(e: KeyboardEvent) {
    if (asked()) return;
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
    <div bind:this={box} role="dialog" aria-modal="true" use:modal aria-labelledby="lb-h" tabindex="-1" class="box card pop-in" data-full={full ? "" : undefined}>
      <div class="head">
        <span class="title"><span class="label t-small">{at + 1} of {files.length} in {where}</span><h2 id="lb-h" class="name">{item.name}</h2></span>
        <span class="tools">
          {#if files.length > 1}
            <button type="button" class="icon-btn press focus" aria-label="Previous file" aria-keyshortcuts="ArrowLeft" onclick={() => step(-1)}><Icon name="prev" /></button>
            <button type="button" class="icon-btn press focus" aria-label="Next file" aria-keyshortcuts="ArrowRight" onclick={() => step(1)}><Icon name="next" /></button>
          {/if}
          <button type="button" class="btn btn-s press focus" class:on={panel === "versions"} aria-pressed={panel === "versions"} onclick={() => (panel = panel === "versions" ? "preview" : "versions")}
            data-testid="open-versions"><Icon name="clock" />Versions</button>
          <button type="button" class="icon-btn press focus desktop-only" aria-label={full ? "Leave full screen" : "Full screen"} aria-pressed={full} aria-keyshortcuts="F"
            onclick={() => (full = !full)} data-testid="lightbox-full"><Icon name={full ? "minimize" : "maximize"} /></button>
          <button type="button" class="icon-btn press focus" aria-label="Close the preview" aria-keyshortcuts="Escape" onclick={onclose}><Icon name="close" /></button>
        </span>
      </div>
      <div class="swipe" onpointerdown={down} onpointerup={up} onpointercancel={() => (from = null)} onpointerout={out} data-testid="lightbox-stage">
        {#key item.name}
          {#if panel === "versions"}
            <DriveVersions {item} path={join(path, item.name)} {folder} {canWrite} {onrestored} />
          {:else}
            <DrivePreview {item} path={join(path, item.name)} {where} {who} {editor} />
          {/if}
        {/key}
      </div>
      <span class="keys t-caption muted desktop-only"><kbd class="key">←</kbd><kbd class="key">→</kbd>other files<kbd class="key">F</kbd>full screen<kbd class="key">Esc</kbd>to close</span>
    </div>
  </div>
{/if}

<style>
  .scrim { position: fixed; inset: 0; z-index: 8; display: flex; align-items: stretch; justify-content: center; padding: var(--space-8); background: var(--scrim); }
  .box { width: 100%; max-width: var(--decide-max); box-sizing: border-box; display: flex; flex-direction: column; gap: var(--space-4); padding: var(--space-6); box-shadow: var(--shadow-dialog); outline: none; }
  .full { padding: 0; }
  .full .box { max-width: none; border-radius: 0; border: 0; }
  .swipe { flex: 1; min-height: 0; display: flex; overflow: auto; touch-action: pan-y; }
  .head { display: flex; align-items: flex-start; gap: var(--space-3); }
  .title { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: var(--space-1); }
  .label { font-weight: var(--ui-weight); color: var(--label); }
  .name { margin: 0; font-size: var(--ui-size); font-weight: var(--body-strong-weight); overflow-wrap: anywhere; }
  .tools { display: flex; align-items: center; gap: var(--space-1); }
  .tools .on { background: var(--accent-tint); color: var(--accent-ink); border-color: var(--accent-tint); }
  .icon-btn { width: var(--control-m); height: var(--control-m); padding: 0; display: flex; align-items: center; justify-content: center; border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: var(--ink-2); cursor: pointer; }
  .icon-btn:hover { background: var(--ground); }
  .keys { display: flex; align-items: center; gap: var(--space-2); }
</style>
