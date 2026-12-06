<script lang="ts">
  import { onMount, tick } from "svelte";
  import Avatar from "../components/Avatar.svelte";
  import Icon from "../components/Icon.svelte";
  import MailArticle from "../components/MailArticle.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { api, type ApiError, type Before, type Reading } from "../lib/api";
  import { fullTime, senderName } from "../lib/format";
  import { ignored } from "../lib/keys";
  import { addrOf, Batch, chips, markedText, nextSender } from "../lib/reading";
  import { announce, cursor, go, handle, here, live, markSeen, route, undo } from "../lib/state.svelte";

  // The reading view of Updates, row 4 of the canvas: every update in full, in its sender's own
  // layout when it has HTML, newest first, ten at a time. Scrolling past an update marks it read; the marks go to the server every two seconds as one batch.
  let { onclear, clearing }: { onclear: () => void; clearing: boolean } = $props();

  const page = 10;
  let items = $state<Reading[]>([]);
  let hidden = $state<string[]>([]);
  let marked = $state<Record<string, boolean>>({});
  let loading = $state(false);
  let end = $state(false);
  let error = $state<ApiError | null>(null);
  const now = new Date();

  async function more() {
    if (loading || end) return;
    loading = true;
    error = null;
    try {
      // Hidden senders are left out on the server, so the loaded column is the start of its list.
      const got = await api.updates(items.length, page);
      items = [...items, ...got.filter((r) => !items.some((x) => x.id === r.id))];
      // Only an empty page ends the column: the server may drop a hidden sender's mail from a full one.
      end = got.length === 0;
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
    marked = {};
    await more();
  }

  onMount(() => {
    void restart();
    api.hidden().then((h) => (hidden = h), handle);
  });

  // Read as you scroll: an update that was on screen counts as read once its bottom edge passes the
  // top, and every update on screen counts once the person scrolls to the end of the column.
  // Both only during a scroll the person makes: wheel, touch or a scroll key starts it, and the scroll events that
  // follow without a pause carry it on. A hide, its undo, a reload or a script moves things without one.
  let last = -Infinity;
  const gap = 200;
  const scrolling = (t: number) => t - last < gap;
  const batch = new Batch();
  // eslint-disable-next-line svelte/prefer-svelte-reactivity -- bookkeeping of the observer, never shown
  const shown = new Set<string>();
  // eslint-disable-next-line svelte/prefer-svelte-reactivity -- bookkeeping of the observer, never shown
  const visible = new Set<string>();
  const queue = (id: string) => {
    if (items.some((r) => r.id === id && r.unread)) batch.add(id);
  };
  let column = $state<HTMLElement>();
  const scrolls = ["wheel", "touchmove", "keydown", "scroll"];
  // j and k scroll the column too: the app moves to the next update and scrolls it into view.
  const keys = [" ", "ArrowDown", "ArrowUp", "PageDown", "PageUp", "End", "Home", "j", "k"];
  $effect(() => {
    void items.length;
    void end;
    if (!column) return;
    let ends = false;
    const read = (t: number) => {
      if (ends && scrolling(t)) for (const id of visible) queue(id);
    };
    // Event times, not the clock: they share the observer's timeline.
    const input = (e: Event) => {
      if (e instanceof KeyboardEvent && (!keys.includes(e.key) || ignored(e))) return;
      // Space on a focused button clicks it on keyup and never scrolls: a jump, a hide or a show. On a link it scrolls.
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
          if (scrolling(e.time) && shown.has(id) && e.boundingClientRect.bottom <= (e.rootBounds?.top ?? 0) + 1) queue(id);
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

  // The next page loads while the end of the column is still a screen away.
  let sentinel = $state<HTMLElement>();
  $effect(() => {
    if (!sentinel) return;
    const o = new IntersectionObserver((e) => e.some((x) => x.isIntersecting) && void more(), { rootMargin: "0% 0% 100% 0%" });
    o.observe(sentinel);
    return () => o.disconnect();
  });

  async function flush() {
    const ids = batch.take();
    if (!ids.length) return;
    try {
      const before = await api.markRead(ids);
      for (const r of items) if (ids.includes(r.id)) [r.unread, marked[r.id]] = [false, true];
      for (const id of ids) markSeen(id);
      // z and Undo take back this batch alone.
      if (before.length) announce(markedText(before.length), () => unmark(ids, before));
    } catch (err) {
      const e = handle(err);
      announce(`Fluyo could not mark those updates read. Try again in a moment.${e.requestId ? ` Request id ${e.requestId}.` : ""}`);
    }
  }

  async function unmark(ids: string[], before: Before[]) {
    await undo(before);
    // Forget they were on screen, or the next observer would mark them read again.
    for (const id of ids) shown.delete(id);
    for (const r of items) if (ids.includes(r.id)) [r.unread, marked[r.id]] = [true, false];
  }

  // shortcut: marks still waiting when the tab closes are lost (a call can't outlive the page), the next scroll sends them again.
  $effect(() => {
    const t = setInterval(flush, 2000);
    return () => {
      clearInterval(t);
      void flush();
    };
  });

  const current = () => Math.max(items.findIndex((r) => r.id === cursor.id), 0);

  // n and the Jump to chips: to an update without scrolling through the ones between, which stay unread.
  async function jump(i: number) {
    if (i < 0) {
      if (!end) await more();
      i = nextSender(items, current());
      if (i < 0) return void (live.text = "No other sender after this one.");
    }
    const r = items[i];
    const el = column?.querySelector<HTMLElement>(`[data-row="${CSS.escape(r.id)}"]`);
    if (!el) return;
    el.scrollIntoView({ block: "start", behavior: "instant" });
    el.focus({ preventScroll: true });
    Object.assign(cursor, { path: route.path, id: r.id, index: i });
    live.text = `${senderName(r.from)}: ${r.subject}`;
  }

  $effect(() => {
    here.reading = { n: () => void jump(nextSender(items, current())) };
    return () => (here.reading = null);
  });

  async function hide(addr: string, name: string) {
    try {
      await api.hide(addr);
      items = items.filter((r) => addrOf(r) !== addr);
      hidden = [...hidden, addr].sort();
      announce(`${name} is hidden from the reading view. Their updates stay in the list.`, () => void show(addr, name));
      await tick();
      if (items.length < page) await more();
    } catch (err) {
      const e = handle(err);
      announce(`Fluyo could not hide ${name}. Try again in a moment.${e.requestId ? ` Request id ${e.requestId}.` : ""}`);
    }
  }

  async function show(addr: string, name = addr) {
    try {
      await api.hide(addr, false);
      hidden = hidden.filter((h) => h !== addr);
      announce(`${name} shows in the reading view again.`);
      await restart();
    } catch (err) {
      const e = handle(err);
      announce(`Fluyo could not show ${name} again. Try again in a moment.${e.requestId ? ` Request id ${e.requestId}.` : ""}`);
    }
  }

  function open(e: MouseEvent, r: Reading) {
    e.preventDefault();
    go(`/message/${encodeURIComponent(r.id)}?from=reading`);
  }

  const senders = $derived(chips(items));
  const unread = $derived(items.filter((r) => r.unread).length);
  const at = $derived(items.length ? addrOf(items[Math.max(items.findIndex((r) => r.id === cursor.id), 0)]) : "");
</script>

{#if items.length}
  <nav aria-label="Jump to a sender" class="jump">
    <span class="t-small muted">Jump to</span>
    {#each senders as c (c.addr)}
      <button type="button" class="chip press focus" class:on={c.addr === at} aria-current={c.addr === at ? "true" : undefined} onclick={() => jump(c.index)}>
        {c.name}{#if c.unread}<span class="dot" aria-label="unread"></span>{/if}
      </button>
    {/each}
    <span class="t-small muted count">{unread ? `${unread} unread of ${items.length}` : `All ${items.length} read`}{end ? "" : " so far"}</span>
  </nav>
{/if}

<div class="items" bind:this={column}>
  {#each items as r, i (r.id)}
    {@const name = senderName(r.from)}
    {@const next = nextSender(items, i)}
    <article class="update card focus" tabindex="-1" data-row={r.id} data-label={`${name}: ${r.subject}`} aria-labelledby={`h-${r.id}`} data-testid="update">
      <MailArticle id={r.id} sender={addrOf(r)} {name}>
        {#snippet top()}
          <header class="top">
            <div class="who">
              <Avatar person={name} size="m" />
              <span class="t-body-strong">{name}</span>
              <span class="t-small muted">{fullTime(r.receivedAt, now)}</span>
              <span class="t-small state" class:read={!r.unread && !marked[r.id]}>
                {#if marked[r.id]}<Icon name="check" />Marked read{:else if r.unread}<span class="dot" aria-hidden="true"></span>Unread{:else}Read{/if}
              </span>
            </div>
            <h2 id={`h-${r.id}`} class="t-display-m subject">{r.subject || "(no subject)"}</h2>
          </header>
        {/snippet}
        {#snippet fallback()}
          {#if r.text.trim()}
            <div class="text t-body-l">{r.text.trim()}</div>
          {:else if r.pictures}
            <div class="none">
              <span class="t-body-strong">No text in this update</span>
              <span class="t-small muted">{name} sent it as pictures only. Its {r.pictures === 1 ? "picture is" : `${r.pictures} pictures are`} attached; open it to see them.</span>
            </div>
          {:else}
            <p class="muted">This update has no text.</p>
          {/if}
        {/snippet}
      </MailArticle>
      <footer class="foot">
        <a href={`/message/${encodeURIComponent(r.id)}?from=reading`} onclick={(e) => open(e, r)} class="btn btn-s btn-ghost press focus open">Open</a>
        {#if next >= 0}
          <button type="button" class="btn btn-s press focus" onclick={() => jump(next)}>Next: {senderName(items[next].from)}</button>
        {/if}
        <button type="button" class="btn btn-s btn-ghost press focus" onclick={() => hide(addrOf(r), name)}><Icon name="block" />Hide {name} here</button>
      </footer>
    </article>
  {/each}
  <!-- Inside the column, so the observer sees it: once it shows, every update on screen counts as read. -->
  {#if end && items.length}
    <div class="end" data-end>
      <span class="t-body-strong">{unread ? "That is every update" : "You have read every update"}</span>
      <span class="t-small muted">{items.length} {items.length === 1 ? "update" : "updates"} from {senders.length} {senders.length === 1 ? "sender" : "senders"}{unread ? "" : ", all read"}. Clear them when you are done: for a few seconds you can undo it, and search still finds every one.</span>
      <button type="button" class="btn press focus" disabled={clearing} onclick={onclear}><Icon name="check" />{clearing ? "Clearing" : "Clear all"}</button>
    </div>
  {/if}
</div>

{#if error}
  <States title="Updates did not load" text="Fluyo could not reach the mail server. Your mail is safe. Try again in a moment." {error} onretry={more} action="Back to the list" href="/stream/updates" />
{:else if loading}
  <section aria-busy="true"><Skeleton label="Loading updates" /></section>
{:else if end && !items.length}
  <States title="Nothing to read yet" art="letter" text="When a sender you sent to Updates writes, the update shows here in full, newest first." action="Back to Inbox" href="/" />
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
  .jump {
    position: sticky; top: 0; z-index: 4; display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2);
    padding: var(--space-3) 0; background: var(--ground); border-bottom: var(--hairline) solid var(--divider);
  }
  .count { margin-left: auto; }
  .chip {
    display: inline-flex; align-items: center; gap: var(--space-2); min-height: var(--control-s); padding: 0 var(--space-4);
    border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill);
    background: var(--surface); color: var(--ink-2); font: inherit; font-size: var(--small-size); font-weight: var(--ui-weight); cursor: pointer;
  }
  .chip.on { background: var(--ink); border-color: var(--ink); color: var(--ground); font-weight: var(--body-strong-weight); }
  .dot { flex: none; width: var(--dot); height: var(--dot); border-radius: 50%; background: var(--accent); }
  .chip.on .dot { background: var(--ground); }
  .items { display: flex; flex-direction: column; gap: var(--space-8); }
  .update { display: flex; flex-direction: column; gap: var(--space-5); padding: var(--space-6); scroll-margin-top: calc(var(--control-l) + var(--space-8)); }
  .update:focus-visible { outline: none; box-shadow: inset 0 0 0 calc(var(--hairline) * 2) var(--accent); }
  .top { display: flex; flex-direction: column; gap: var(--space-3); }
  .who { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-3); }
  .state { margin-left: auto; display: inline-flex; align-items: center; gap: var(--space-2); color: var(--accent); }
  .state.read { color: var(--muted); }
  .subject { margin: 0; }
  .text { max-width: var(--measure-body); white-space: pre-wrap; overflow-wrap: anywhere; }
  .none {
    display: flex; flex-direction: column; gap: var(--space-2); max-width: var(--measure-body); padding: var(--space-5) var(--space-6);
    border: var(--hairline) dashed var(--border-dashed); border-radius: var(--radius-card);
  }
  .foot { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); padding-top: var(--space-4); border-top: var(--hairline) solid var(--divider); }
  .open { order: 3; margin-left: auto; }
  .hidden { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-1) var(--space-3); margin: 0; }
  .link { padding: 0; border: 0; background: none; color: var(--accent); font: inherit; font-weight: var(--ui-weight); cursor: pointer; }
  .end {
    display: flex; flex-direction: column; align-items: center; gap: var(--space-3); padding: var(--space-8) var(--space-6);
    border: var(--hairline) dashed var(--border-dashed); border-radius: var(--radius-card); text-align: center;
  }
  .end .muted { max-width: var(--measure-text); }
</style>
