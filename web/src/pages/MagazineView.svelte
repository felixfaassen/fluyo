<script lang="ts">
  import { untrack } from "svelte";
  import Icon from "../components/Icon.svelte";
  import States from "../components/States.svelte";
  import { api, type ApiError, type Before, type Story } from "../lib/api";
  import { ignored } from "../lib/keys";
  import { Batch, markedText } from "../lib/reading";
  import { dayName, finished, leadOf, magazine, sections, storyHref } from "../lib/stories";
  import { announce, go, handle, markSeen, stories as changed, undo } from "../lib/state.svelte";

  // Updates as a magazine, row 16 of the Mail canvas: every newsletter split into its stories, the newest
  // with a picture as the lead, then Today, Yesterday and Earlier this week. A newsletter is read once
  // every story of it was scrolled past; the marks go to the server every two seconds as one batch.
  const page = 30;
  let items = $state<Story[]>([]);
  let hidden = $state<string[]>([]);
  let loading = $state(false);
  let end = $state(false);
  let error = $state<ApiError | null>(null);
  const now = new Date();
  const old = (s: Story) => !sections([s], now).length;

  async function more() {
    if (loading || end) return;
    loading = true;
    error = null;
    try {
      const got = await api.stories(items.length, page);
      items = [...items, ...got.filter((s) => !items.some((x) => x.id === s.id))];
      // The magazine holds a week: a story older than that ends it, and so does an empty page.
      end = got.length === 0 || got.some(old);
      magazine.items = items;
    } catch (err) {
      error = handle(err);
    } finally {
      loading = false;
    }
  }

  async function restart() {
    shown.clear();
    visible.clear();
    items = [];
    end = false;
    await more();
  }

  $effect(() => {
    void changed.version;
    untrack(() => {
      void restart();
      api.hidden().then((h) => (hidden = h), handle);
    });
  });

  const lead = $derived(leadOf(items));
  const groups = $derived(sections(items.filter((s) => s !== lead), now));
  const name = (s: Story) => s.sender.name || s.sender.email;
  const addr = (s: Story) => s.sender.email.toLowerCase();
  // The blocked-pictures hint goes before a newsletter's first story in a section.
  const firstOf = (list: Story[], i: number) => list.findIndex((x) => x.messageId === list[i].messageId) === i;

  // Read as you scroll, as the reading view did (#79): a story that was on screen counts as seen once
  // its bottom edge passes the top, and every story on screen counts once the end shows. Both only
  // during a scroll the person makes: wheel, touch or a scroll key starts it, and the scroll events
  // that follow without a pause carry it on.
  let last = -Infinity;
  const gap = 200;
  const scrolling = (t: number) => t - last < gap;
  const batch = new Batch();
  // eslint-disable-next-line svelte/prefer-svelte-reactivity -- bookkeeping of the observer, never shown
  const shown = new Set<string>();
  // eslint-disable-next-line svelte/prefer-svelte-reactivity -- bookkeeping of the observer, never shown
  const visible = new Set<string>();
  const see = (id: string) => {
    magazine.seen.add(id);
    for (const m of finished(items, magazine.seen, end)) batch.add(m);
  };
  let column = $state<HTMLElement>();
  const scrolls = ["wheel", "touchmove", "keydown", "scroll"];
  const keys = [" ", "ArrowDown", "ArrowUp", "PageDown", "PageUp", "End", "Home", "j", "k"];
  $effect(() => {
    void items.length;
    void end;
    if (!column) return;
    let ends = false;
    const read = (t: number) => {
      if (ends && scrolling(t)) for (const id of visible) see(id);
    };
    const input = (e: Event) => {
      if (e instanceof KeyboardEvent && (!keys.includes(e.key) || ignored(e))) return;
      if ((e as KeyboardEvent).key === " " && (e.target as Element).closest?.("button, summary, [role=button]")) return;
      if (e.type === "scroll" && !scrolling(e.timeStamp)) return;
      last = e.timeStamp;
      read(e.timeStamp);
    };
    const o = new IntersectionObserver((entries) => {
      for (const e of entries) {
        const el = e.target as HTMLElement;
        if (el.dataset.end !== undefined) {
          ends = e.isIntersecting;
          read(e.time);
          continue;
        }
        const id = el.dataset.row ?? "";
        if (e.isIntersecting) {
          shown.add(id);
          visible.add(id);
        } else {
          visible.delete(id);
          if (scrolling(e.time) && shown.has(id) && e.boundingClientRect.bottom <= (e.rootBounds?.top ?? 0) + 1) see(id);
        }
      }
    });
    for (const el of column.querySelectorAll("[data-row], [data-end]")) o.observe(el);
    // shortcut: dragging the scrollbar sends none of these, so it marks nothing; add a scrollbar signal if people miss it.
    for (const t of scrolls) addEventListener(t, input, { capture: true, passive: true });
    return () => {
      o.disconnect();
      for (const t of scrolls) removeEventListener(t, input, { capture: true });
    };
  });

  let sentinel = $state<HTMLElement>();
  $effect(() => {
    if (!sentinel) return;
    const o = new IntersectionObserver((e) => e.some((x) => x.isIntersecting) && void more(), { rootMargin: "0% 0% 100% 0%" });
    o.observe(sentinel);
    return () => o.disconnect();
  });

  const unread = (ids: string[], on: boolean) => {
    for (const s of items) if (ids.includes(s.messageId)) s.unread = on;
  };

  async function flush() {
    const ids = batch.take();
    if (!ids.length) return;
    try {
      const before = await api.markRead(ids);
      unread(ids, false);
      for (const id of ids) markSeen(id);
      if (before.length) announce(markedText(before.length), () => unmark(ids, before));
    } catch (err) {
      const e = handle(err);
      announce(`Fluyo could not mark those updates read. Try again in a moment.${e.requestId ? ` Request id ${e.requestId}.` : ""}`);
    }
  }

  async function unmark(ids: string[], before: Before[]) {
    await undo(before);
    // Forget their stories were seen, or the next scroll would mark them read again.
    for (const s of items.filter((x) => ids.includes(x.messageId))) {
      shown.delete(s.id);
      magazine.seen.delete(s.id);
    }
    unread(ids, true);
  }

  // shortcut: marks still waiting when the tab closes are lost, the next scroll sends them again.
  $effect(() => {
    const t = setInterval(flush, 2000);
    return () => {
      clearInterval(t);
      void flush();
    };
  });

  function open(e: MouseEvent, s: Story) {
    if (e.metaKey || e.ctrlKey || e.shiftKey) return;
    e.preventDefault();
    go(storyHref(s.id));
  }

  async function pictures(s: Story) {
    const n = name(s);
    try {
      await api.showImages(addr(s));
      announce(`Pictures from ${n} load from now on.`, () => void api.showImages(addr(s), false).then(restart, handle));
      await restart();
    } catch (err) {
      const e = handle(err);
      announce(`Fluyo could not change the pictures of ${n}. Try again in a moment.${e.requestId ? ` Request id ${e.requestId}.` : ""}`);
    }
  }

  async function show(h: string) {
    try {
      await api.hide(h, false);
      hidden = hidden.filter((x) => x !== h);
      announce(`${h} shows in the reading view again.`);
      await restart();
    } catch (err) {
      const e = handle(err);
      announce(`Fluyo could not show ${h} again. Try again in a moment.${e.requestId ? ` Request id ${e.requestId}.` : ""}`);
    }
  }
</script>

{#snippet meta(s: Story)}
  <span class="meta t-small">
    {#if s.unread}<span class="dot" aria-label="unread"></span>{/if}<span class="from">{name(s)}</span><span aria-hidden="true">·</span><span class="muted">{dayName(s.receivedAt, now)}</span>
  </span>
{/snippet}

<div bind:this={column} class="magazine">
  {#if lead}
    <a href={storyHref(lead.id)} onclick={(e) => open(e, lead)} class="lead focus" data-row={lead.id} data-label={`${name(lead)}: ${lead.title}`} data-testid="story">
      <img src={lead.picture} alt="" referrerpolicy="no-referrer" />
      <span class="words">
        <span class="t-display-l title">{lead.title}</span>
        {#if lead.lead}<span class="t-body-l ink-2">{lead.lead}</span>{/if}
        {@render meta(lead)}
      </span>
    </a>
  {/if}

  {#each groups as g (g.label)}
    <section aria-label={g.label} class="group">
      <h2 class="section-title">{g.label}</h2>
      <div class="grid">
        {#each g.items as s, i (s.id)}
          {#if s.images === "blocked" && firstOf(g.items, i)}
            <div class="hint" role="note" data-testid="pictures-blocked">
              <Icon name="image" />
              <p class="t-small grow">Pictures from {name(s)} are not loaded, so its stories show without them. Loading them tells the sender you opened the mail.</p>
              <button type="button" class="btn btn-s press focus" onclick={() => pictures(s)}>Show pictures from {name(s)}</button>
            </div>
          {/if}
          <a href={storyHref(s.id)} onclick={(e) => open(e, s)} class="story focus" class:card={!s.picture} data-row={s.id} data-label={`${name(s)}: ${s.title}`} data-testid="story">
            {#if s.picture}<img src={s.picture} alt="" loading="lazy" referrerpolicy="no-referrer" />{/if}
            <span class="t-display-s title">{s.title}</span>
            {#if s.lead}<span class="t-body ink-2 clip" class:long={!s.picture}>{s.lead}</span>{/if}
            {@render meta(s)}
          </a>
        {/each}
      </div>
    </section>
  {/each}

  {#if end && items.length}
    <p class="t-small muted end" data-end>
      That is everything from the last seven days. Older stories stay in <a href="/stream/updates" onclick={(e) => (e.preventDefault(), go("/stream/updates"))}>the list</a>.
    </p>
  {/if}
</div>

{#if error}
  <States title="Updates did not load" text="Fluyo could not reach the mail server. Your mail is safe. Try again in a moment." {error} onretry={more} action="Back to the list" href="/stream/updates" />
{:else if loading && !items.length}
  <section aria-busy="true" class="skeleton" aria-label="Loading your Updates">
    <div class="block big"></div>
    <div class="grid">{#each [0, 1, 2, 3, 4, 5] as i (i)}<div class="block"></div>{/each}</div>
    <p class="t-small muted">Loading your Updates…</p>
  </section>
{:else if end && !items.length}
  <States title="Nothing new to read" art="letter" text="When a newsletter arrives, its stories show up here, one by one, with their pictures." action="Back to Inbox" href="/" />
{/if}

{#if hidden.length}
  <p class="t-small muted hidden">
    Hidden from the reading view: {hidden.join(", ")}. Their updates still arrive in the list.
    {#each hidden as h (h)}<button type="button" class="link focus" onclick={() => show(h)}>Show {h} again</button>{/each}
  </p>
{/if}

{#if !end}
  <div bind:this={sentinel} aria-hidden="true"></div>
{/if}

<style>
  .magazine { display: flex; flex-direction: column; gap: var(--space-10); }
  a { color: inherit; text-decoration: none; }
  img { display: block; width: 100%; object-fit: cover; border-radius: var(--radius-card); background: var(--surface-chip); }
  .lead { display: grid; grid-template-columns: 4fr 3fr; align-items: center; gap: var(--space-8); }
  .lead img { aspect-ratio: 4 / 3; }
  .words { display: flex; flex-direction: column; gap: var(--space-4); min-width: 0; }
  .title { margin: 0; overflow-wrap: anywhere; }
  .ink-2 { color: var(--ink-2); }
  .group { display: flex; flex-direction: column; gap: var(--space-5); }
  .section-title { display: flex; align-items: center; gap: var(--space-4); }
  .section-title::after { content: ""; flex: 1; border-top: var(--hairline) solid var(--divider); }
  .grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: var(--space-8) var(--space-6); align-items: start; }
  .story { display: flex; flex-direction: column; gap: var(--space-2); border-radius: var(--radius-card); }
  .story img { aspect-ratio: 3 / 2; margin-bottom: var(--space-2); }
  .story.card { padding: var(--space-5) var(--space-6); background: var(--surface); }
  /* Every story is a link: on hover the title turns accent, a picture dims and a text card darkens. */
  .lead, .story { cursor: pointer; }
  .lead img, .story img, .title { transition: opacity var(--duration-fast) var(--ease-out), color var(--duration-fast) var(--ease-out); }
  @media (hover: hover) {
    .lead:hover .title, .story:hover .title { color: var(--accent-hover); }
    .lead:hover img, .story:hover img { opacity: .85; }
    .story.card:hover { background: var(--surface-chip); }
  }
  @media (prefers-reduced-motion: reduce) { .lead img, .story img, .title { transition: none; } }
  .clip { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; }
  .clip.long { -webkit-line-clamp: 4; line-clamp: 4; }
  .meta { display: inline-flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .from { font-weight: var(--ui-weight); color: var(--ink-2); }
  .dot { flex: none; width: var(--dot); height: var(--dot); border-radius: 50%; background: var(--accent); }
  .hint {
    grid-column: 1 / -1; display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-4);
    padding: var(--space-3) var(--space-3) var(--space-3) var(--space-5);
    border-radius: var(--radius-card); background: var(--hint); border: var(--hairline) solid var(--hint-border);
  }
  .hint p { margin: 0; }
  .grow { flex: 1 1 var(--hint-text-basis); }
  .end { margin: 0; text-align: center; }
  .end a { color: var(--accent); text-decoration: underline; }
  .skeleton { display: flex; flex-direction: column; gap: var(--space-8); align-items: stretch; text-align: center; }
  .block { aspect-ratio: 3 / 2; border-radius: var(--radius-card); background: var(--border); }
  .block.big { width: 60%; aspect-ratio: 4 / 3; }
  .hidden { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-1) var(--space-3); margin: 0; }
  .link { padding: 0; border: 0; background: none; color: var(--accent); font: inherit; font-weight: var(--ui-weight); cursor: pointer; }
</style>
