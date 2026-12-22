<script module lang="ts">
  // Bumped per sender when their pictures are allowed or blocked, so every article of theirs reloads.
  const versions = $state<Record<string, number>>({});
</script>

<script lang="ts">
  import type { Snippet } from "svelte";
  import { api, type Article } from "../lib/api";
  import { announce, handle } from "../lib/state.svelte";

  // A message in its sender's own layout, row 4 of the Mail canvas (#71): a sandboxed frame without
  // scripts, sized to its content and fit to the reading width. The hero picture goes above top;
  // fallback shows a message without HTML, and any message until its article arrives.
  let { id, sender, name, top, fallback }: { id: string; sender: string; name: string; top?: Snippet; fallback: Snippet } = $props();

  let article = $state<Article | null>(null);
  let near = $state(false);
  let original = $state(false);
  let sent = $state(0); // the width the layout was sent at, when wider than the reading width
  let scale = $state(1);
  let root = $state<HTMLElement>();
  let box = $state<HTMLElement>();
  let frame = $state<HTMLIFrameElement>();

  // The article loads once it comes within a screen of view, and again when its sender's pictures change.
  $effect(() => {
    if (!root) return;
    const o = new IntersectionObserver((e) => e.some((x) => x.isIntersecting) && (near = true), { rootMargin: "100% 0% 100% 0%" });
    o.observe(root);
    return () => o.disconnect();
  });
  $effect(() => {
    void versions[sender];
    if (near) api.article(id).then((a) => (article = a), (err) => (handle(err), (article = { id, html: "", images: "none", hero: "" })));
  });

  // Height to the content; a layout wider than the reading width is scaled down, or scrolls in the original.
  function fit() {
    const doc = frame?.contentDocument;
    if (!frame || !box || !doc?.body) return;
    const w = box.clientWidth;
    frame.style.width = `${w}px`;
    const natural = Math.max(w, doc.documentElement.scrollWidth);
    frame.style.width = `${natural}px`;
    const h = doc.body.scrollHeight;
    frame.style.height = `${h}px`;
    sent = natural > w ? natural : 0;
    scale = original ? 1 : w / natural;
    box.style.height = `${Math.ceil(h * scale)}px`;
  }

  $effect(() => {
    void original;
    fit();
  });

  function loaded() {
    const doc = frame?.contentDocument;
    if (!doc) return;
    const css = getComputedStyle(document.documentElement);
    const style = doc.createElement("style");
    const v = (n: string) => css.getPropertyValue(n);
    style.textContent = `img[data-blocked]{display:inline-block;min-width:${v("--control-l")};min-height:${v("--control-l")};background:${v("--surface-chip")};outline:${v("--hairline")} dashed ${v("--border-dashed")};outline-offset:calc(${v("--hairline")} * -1)}`;
    doc.head.append(style);
    // The frame has no popup permission: links open from this page, away from Fluyo's origin and opener.
    const follow = (e: MouseEvent) => {
      const a = (e.target as Element | null)?.closest?.("a");
      if (!a) return;
      e.preventDefault();
      const href = a.getAttribute("href") ?? "";
      if (/^(https?|mailto):/i.test(href)) window.open(href, "_blank", "noopener,noreferrer");
    };
    doc.addEventListener("click", follow);
    doc.addEventListener("auxclick", follow);
    new ResizeObserver(fit).observe(doc.body);
    fit();
  }

  $effect(() => {
    if (!box) return;
    const o = new ResizeObserver(() => fit());
    o.observe(box);
    return () => o.disconnect();
  });

  async function images(show: boolean) {
    try {
      await api.showImages(sender, show);
      versions[sender] = (versions[sender] ?? 0) + 1;
      if (show) announce(`Images from ${name} load from now on.`, () => void images(false));
      else announce(`Images from ${name} are blocked again.`);
    } catch (err) {
      const e = handle(err);
      announce(`Fluyo could not change the images of ${name}. Try again in a moment.${e.requestId ? ` Request id ${e.requestId}.` : ""}`);
    }
  }
</script>

<div class="article" bind:this={root}>
  {#if article?.hero}<img class="hero" src={article.hero} alt="" referrerpolicy="no-referrer" data-testid="hero" />{/if}
  {@render top?.()}
  {#if !article?.html}
    {@render fallback()}
  {:else}
    {#if article.images === "blocked"}
      <div class="hint" role="note" data-testid="images-blocked">
        <p class="t-ui grow">Images from {name} are not loaded. Loading them tells the sender that you opened it.</p>
        <button type="button" class="btn btn-s press focus" onclick={() => images(true)}>Show images from this sender</button>
      </div>
    {/if}
    <!-- The sender's own colours sit on a light surface in both modes. -->
    <div class="box mode-light" class:original bind:this={box}>
      <iframe
        bind:this={frame}
        title={`The message from ${name}, in its own layout`}
        sandbox="allow-same-origin"
        srcdoc={article.html}
        loading="lazy"
        style:transform={`scale(${scale})`}
        onload={loaded}
        data-testid="article-frame"
      ></iframe>
    </div>
    <p class="meta t-small muted">
      <span>{sent && !original ? `Sent ${sent} px wide, shown at ${Math.round(scale * 100)}% to fit the reading width.` : sent ? `Shown at the width it was sent, ${sent} px.` : "The sender's own layout, at reading width."}</span>
      {#if sent}<button type="button" class="link focus" onclick={() => (original = !original)}>{original ? "Fit to the reading width" : "See the original layout"}</button>{/if}
      {#if article.images === "allowed"}
        <span class="allowed">Images from {name} load. <button type="button" class="link focus" onclick={() => images(false)}>Block them again</button></span>
      {/if}
    </p>
  {/if}
</div>

<style>
  .article { display: flex; flex-direction: column; gap: var(--space-5); min-width: 0; }
  .hero { display: block; width: 100%; aspect-ratio: 21 / 8; object-fit: cover; border-radius: var(--radius-card); }
  .hint {
    display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-4); padding: var(--space-3) var(--space-3) var(--space-3) var(--space-5);
    border-radius: var(--radius-card); background: var(--hint); border: var(--hairline) solid var(--hint-border);
  }
  .hint p { margin: 0; }
  .grow { flex: 1 1 var(--hint-text-basis); }
  .box { overflow: hidden; border: var(--hairline) solid var(--border); border-radius: var(--radius-card); background: var(--surface); }
  .box.original { overflow-x: auto; }
  iframe { display: block; border: 0; transform-origin: 0 0; }
  .meta { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-1) var(--space-3); margin: 0; }
  .allowed { flex-basis: 100%; }
  .link { padding: 0; border: 0; background: none; color: var(--accent); font: inherit; font-weight: var(--ui-weight); cursor: pointer; }
</style>
