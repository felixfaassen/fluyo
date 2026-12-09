<script lang="ts" module>
  import { readAppearance, type Appearance } from "../lib/theme";

  // One choice for the page: the desktop corner and the phone header show the same.
  const chosen = $state({ value: readAppearance() });
</script>

<script lang="ts">
  import { saveAppearance } from "../lib/theme";
  import Icon from "./Icon.svelte";

  // The appearance button (canvas row 18): the contrast icon at the top right of every page, and in
  // the phone header; its menu holds Light, Dark and System, with a check on the one in use.
  const options = [
    { key: "light", label: "Light", icon: "sun" },
    { key: "dark", label: "Dark", icon: "moon" },
    { key: "system", label: "System", icon: "monitor" },
  ] as const;
  const label = $derived(`Appearance: ${options.find((o) => o.key === chosen.value)?.label}`);
  let menu = $state<HTMLDetailsElement>();

  function pick(a: Appearance) {
    chosen.value = a;
    saveAppearance(a);
    if (!menu) return;
    menu.open = false;
    menu.querySelector<HTMLElement>("summary")?.focus();
  }

  // The arrow keys walk the three choices; Escape closes the menu (App's key handler).
  function arrows(e: KeyboardEvent) {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    e.preventDefault();
    const items = [...(menu?.querySelectorAll<HTMLElement>("[role=menuitemradio]") ?? [])];
    const i = items.indexOf(document.activeElement as HTMLElement);
    items[(i + (e.key === "ArrowDown" ? 1 : items.length - 1)) % items.length]?.focus();
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<details class="menu-anchor" bind:this={menu} onkeydown={arrows} data-testid="appearance">
  <summary class="appearance press focus" aria-label={label} title={label}><Icon name="contrast" class="icon-l" /></summary>
  <div class="menu card" role="menu" aria-label="Appearance">
    {#each options as o (o.key)}
      <button type="button" role="menuitemradio" aria-checked={chosen.value === o.key} class="menu-item row-hover focus" onclick={() => pick(o.key)}>
        <Icon name={o.icon} />{o.label}{#if chosen.value === o.key}<span class="on"><Icon name="check" /></span>{/if}
      </button>
    {/each}
  </div>
</details>

<style>
  .appearance {
    display: flex; align-items: center; justify-content: center; width: var(--control-l); height: var(--control-l);
    border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); color: var(--muted); cursor: pointer;
  }
  .appearance:hover, [open] > .appearance { color: var(--ink); background: var(--surface); }
  .on { display: flex; margin-left: auto; }
  .on :global(svg) { color: var(--accent); }
</style>
