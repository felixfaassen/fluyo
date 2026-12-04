<script lang="ts">
  let { variant = "list", label }: { variant?: "list" | "thread"; label: string } = $props();
  const rows = [["30%", "55%", "80%"], ["24%", "62%", "70%"], ["34%", "48%", "76%"], ["28%", "58%", "66%"]];
  const lines = ["92%", "100%", "84%", "96%", "70%", "40%"];
</script>

<!-- Polite like a status, without the role: the status line is the page's one status. -->
<div aria-live="polite">
  <span class="sr">{label}</span>
  {#if variant === "list"}
    <div class="card pulse" aria-hidden="true">
      {#each rows as w, i (i)}
        <div class="row" class:line={i > 0}>
          <span class="circle l"></span>
          <span class="bars">{#each w as width, j (j)}<span class="bar" style:width></span>{/each}</span>
          <span class="bar"></span>
        </div>
      {/each}
    </div>
  {:else}
    <div class="thread pulse" aria-hidden="true">
      <div class="card collapsed"></div>
      <div class="card open">
        <div class="head"><span class="circle xl"></span><span class="bars"><span class="bar" style:width="30%"></span><span class="bar" style:width="45%"></span></span></div>
        <div class="bars body">{#each lines as width, i (i)}<span class="bar" style:width></span>{/each}</div>
      </div>
    </div>
  {/if}
</div>

<style>
  .row { display: grid; grid-template-columns: var(--avatar-l) minmax(0, 1fr) var(--space-10); gap: var(--space-4); align-items: start; padding: var(--space-5); }
  .line { border-top: var(--hairline) solid var(--divider); }
  .circle { border-radius: 50%; background: var(--divider); }
  .l { width: var(--avatar-l); height: var(--avatar-l); }
  .xl { width: var(--avatar-xl); height: var(--avatar-xl); }
  .bars { display: flex; flex-direction: column; gap: var(--space-3); }
  .bar { height: var(--bar); border-radius: var(--radius-pill); background: var(--divider); }
  .thread { display: flex; flex-direction: column; gap: var(--space-3); }
  .collapsed { height: calc(var(--control-l) + var(--space-4)); }
  .open { padding: var(--space-7) var(--space-8) var(--space-8); display: flex; flex-direction: column; gap: var(--space-6); }
  .head { display: grid; grid-template-columns: var(--avatar-xl) minmax(0, 1fr); gap: var(--space-3); align-items: center; }
  .body { max-width: var(--measure-body); }
</style>
