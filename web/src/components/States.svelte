<script lang="ts" module>
  export type Art = "calm" | "letter" | "unplugged";
</script>

<script lang="ts">
  // EmptyState and ErrorNotice of the design system: an illustration, a kind sentence and a next
  // step; an error adds Try again and the request id in mono.
  import type { ApiError } from "../lib/api";
  import { go } from "../lib/state.svelte";
  import Icon from "./Icon.svelte";

  // action is a link with href, or a button with onaction.
  let { title, text, art = "calm", error, onretry, action, href, onaction }: {
    title: string; text: string; art?: Art; error?: ApiError | null; onretry?: () => void; action?: string; href?: string; onaction?: () => void;
  } = $props();

  let copied = $state(false);
  async function copy() {
    await navigator.clipboard?.writeText(error?.requestId ?? "");
    copied = true;
  }
  function follow(e: MouseEvent) {
    if (!href) return;
    e.preventDefault();
    go(href);
  }
</script>

<section class={error ? "notice card" : "empty"} role={error ? "alert" : undefined}>
  <svg class="art pop-in" viewBox="0 0 120 120" fill="none" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <ellipse cx="60" cy="102" rx="42" ry="5" class="shadow" />
    {#if error}
      <path d="M12 60h20" class="ink" />
      <rect x="32" y="46" width="22" height="28" rx="8" class="paper ink" />
      <path d="M54 54h8M54 66h8" class="ink" />
      <rect x="72" y="46" width="22" height="28" rx="8" class="warm" />
      <path d="M94 60h14" class="warm-line" />
      <path d="M64 38l-2 6M70 38l2 6M64 82l-2-6M70 82l2-6" class="spark" />
    {:else if art === "letter"}
      <rect x="20" y="42" width="80" height="54" rx="10" class="paper ink" />
      <path d="M24 48l36 25 36-25" class="ink" />
      <circle cx="92" cy="40" r="14" class="tint" />
      <path d="M86 40.5l4 4 8-8.5" class="accent" />
    {:else}
      <circle cx="60" cy="58" r="22" class="tint" />
      <path d="M22 66h76" class="gap" />
      <path d="M24 70c6-4 12 4 18 0s12 4 18 0 12 4 18 0 12 4 18 0" class="ink" />
      <path d="M34 82c6-4 12 4 18 0s12 4 18 0 12 4 18 0" class="ink" />
    {/if}
  </svg>
  <h2 class={error ? "t-display-s" : "t-display-m fade-in"}>{title}</h2>
  <p class="muted text">{text}</p>
  <div class="actions">
    {#if error && onretry}<button type="button" class="btn btn-primary btn-l press focus" onclick={onretry}>Try again</button>{/if}
    {#if action && href}<a {href} onclick={follow} class="btn btn-l press focus {error ? 'btn-ghost' : ''}">{action}</a>
    {:else if action && onaction}<button type="button" onclick={onaction} class="btn btn-primary btn-l press focus">{action}</button>{/if}
  </div>
  {#if error?.requestId}
    <p class="t-small muted rid">
      <span>Still not working? Give your admin this request id:</span>
      <span class="chip"><span class="mono" data-testid="request-id">{error.requestId}</span>
        <button type="button" class="copy press focus" aria-label={copied ? "Copied" : "Copy request id"} onclick={copy}><Icon name="copy" /></button>
      </span>
    </p>
  {/if}
</section>

<style>
  section { display: flex; flex-direction: column; align-items: center; gap: var(--space-4); text-align: center; }
  .empty { padding: var(--space-14) var(--space-6) var(--space-6); }
  .notice { padding: var(--space-10) var(--space-8); }
  .art { width: calc(var(--space-16) * 1.75); height: calc(var(--space-16) * 1.75); }
  .text { max-width: var(--measure-text); }
  .actions { display: flex; flex-wrap: wrap; justify-content: center; gap: var(--space-2); }
  .actions:empty { display: none; }
  .rid { display: flex; flex-wrap: wrap; justify-content: center; align-items: center; gap: var(--space-2); }
  .chip { display: inline-flex; align-items: center; gap: var(--space-2); padding: var(--space-1) var(--space-1) var(--space-1) var(--space-3); border-radius: var(--radius-pill); background: var(--surface-chip); color: var(--ink); }
  .copy { display: flex; align-items: center; justify-content: center; width: var(--avatar-s); height: var(--avatar-s); padding: 0; border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: var(--ink-2); cursor: pointer; }
  .shadow { fill: var(--divider); stroke: none; }
  .paper { fill: var(--surface); }
  .ink { stroke: var(--ink-2); }
  .tint { fill: var(--accent-tint); stroke: var(--accent); }
  .accent { stroke: var(--accent); }
  .gap { stroke: var(--ground); stroke-width: 10; }
  .warm { fill: var(--status-remind-bg); stroke: var(--status-remind-fg); }
  .warm-line { stroke: var(--status-remind-fg); }
  .spark { stroke: var(--muted); }
</style>
