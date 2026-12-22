<script lang="ts" module>
  /** How an event looks: yours, invited and not answered, private, a colleague's tint, a picked time. */
  export type Look = "own" | "tent" | "priv" | "c0" | "c1" | "c2" | "c3" | "c4" | "pick";
  /** One event in a lane, in hours of its day (s to e). */
  export interface Block {
    key: string;
    title: string;
    time: string;
    s: number;
    e: number;
    look: Look;
    lock?: boolean;
    selected?: boolean;
    /** Opens the event; without it the block only shows. */
    href?: string;
    /** Acts on a click, such as taking a drawn option out; it shows as a button. */
    onselect?: () => void;
    /** What a screen reader and the keys say for it. */
    label: string;
  }
  /** A column's lanes: main holds blocks with their text, bar the narrow colour bars of a colleague beside yours. */
  export interface Lane {
    key: string;
    bar?: boolean;
    blocks: Block[];
  }
  export type Head =
    | { kind: "day"; dow: string; num: string; today: boolean }
    | { kind: "person"; name: string; person?: string; sub: string; self: boolean; dot: Look | "" };
  export interface Col {
    key: string;
    label: string;
    head: Head;
    allday: { key: string; title: string; look: Look }[];
    lanes: Lane[];
    today?: boolean;
    /** Now, in hours, when the column is today. */
    now?: number | null;
  }
</script>

<script lang="ts">
  import { layout } from "../lib/calendar";
  import { go } from "../lib/state.svelte";
  import Avatar from "./Avatar.svelte";
  import Icon from "./Icon.svelte";

  // The time grid of Calendar canvas row 1: days or people as columns, the hours down the side, each event at its time.
  // Events that overlap share the width; a colleague beside yours in the week is a narrow bar with the
  // title as its tooltip. onpick, when set, takes a click on empty time as a start, in hours of that column.
  // ondraw, when set, draws a stretch: a drag with the mouse, or a touch held a moment and then dragged,
  // reported in quarter hours of that column while it moves and once more (done) when it ends.
  let { cols, from, to, label, onpick, ondraw }: {
    cols: Col[]; from: number; to: number; label: string;
    onpick?: (col: Col, hour: number) => void;
    ondraw?: (col: Col, s: number, e: number, done: boolean) => void;
  } = $props();

  const hours = $derived(Array.from({ length: to - from - 1 }, (_, i) => from + i + 1));
  const pct = (h: number) => `${((h - from) / (to - from)) * 100}%`;
  const two = (n: number) => String(n).padStart(2, "0");
  const placed = (l: Lane) => layout(l.blocks.map((b) => ({ item: b, s: Math.max(b.s, from), e: Math.min(b.e, to) })));
  const hasAllDay = $derived(cols.some((c) => c.allday.length));
  const columns = $derived(`var(--space-14) repeat(${cols.length}, minmax(0, 1fr))`);

  function open(e: MouseEvent, href: string) {
    if (e.metaKey || e.ctrlKey || e.shiftKey) return;
    e.preventDefault();
    e.stopPropagation();
    go(href);
  }
  // Drawing: the quarter hour the stretch started at, and the column it is in.
  let drag: { col: Col; el: HTMLElement; at: number } | null = null;
  const quarter = (el: HTMLElement, y: number, snap: (n: number) => number) => {
    const r = el.getBoundingClientRect();
    return Math.min(to, Math.max(from, snap((from + ((y - r.top) / r.height) * (to - from)) * 4) / 4));
  };
  function drawTo(y: number, done: boolean) {
    if (!drag) return;
    const h = quarter(drag.el, y, Math.round);
    const [s, e] = h > drag.at ? [drag.at, h] : [h, drag.at + 0.25];
    ondraw?.(drag.col, s, Math.max(e, s + 0.25), done);
    if (done) drag = null;
  }
  function begin(el: HTMLElement, c: Col, y: number) {
    drag = { col: c, el, at: quarter(el, y, Math.floor) };
    drawTo(y, false);
  }
  const onButton = (t: EventTarget | null) => !!(t as HTMLElement | null)?.closest("a, button");
  function down(e: PointerEvent, c: Col) {
    if (!ondraw || e.pointerType === "touch" || e.button !== 0 || onButton(e.target)) return;
    e.preventDefault();
    (e.currentTarget as HTMLElement).setPointerCapture?.(e.pointerId);
    begin(e.currentTarget as HTMLElement, c, e.clientY);
  }
  // On a touch screen a held touch starts drawing, so a quick swipe still scrolls. The listeners sit
  // on the body once: touchmove must be able to stop the scroll while drawing, so it is not passive.
  let body = $state<HTMLElement>();
  $effect(() => {
    const el = body;
    if (!el || !ondraw) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let y = 0;
    const start = (e: TouchEvent) => {
      const col = (e.target as HTMLElement).closest<HTMLElement>(".col");
      const c = cols[Number(col?.dataset.i)];
      if (!col || !c || e.touches.length !== 1 || onButton(e.target)) return;
      y = e.touches[0].clientY;
      timer = setTimeout(() => begin(col, c, y), 350);
    };
    const move = (e: TouchEvent) => {
      y = e.touches[0].clientY;
      if (drag) {
        e.preventDefault();
        drawTo(y, false);
      } else clearTimeout(timer);
    };
    const end = () => {
      clearTimeout(timer);
      drawTo(y, true);
    };
    const on = [["touchstart", start, { passive: true }], ["touchmove", move, { passive: false }], ["touchend", end], ["touchcancel", end]] as const;
    for (const [n, f, o] of on) el.addEventListener(n, f as EventListener, o);
    return () => {
      clearTimeout(timer);
      for (const [n, f] of on) el.removeEventListener(n, f as EventListener);
    };
  });

  // A click on empty time picks it: the quarter hour under the pointer.
  function pick(e: MouseEvent, c: Col) {
    if (!onpick || (e.target as HTMLElement).closest("a")) return;
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    const h = from + ((e.clientY - r.top) / r.height) * (to - from);
    onpick(c, Math.round(h * 4) / 4);
  }
</script>

<div role="grid" aria-label={label} class="grid">
  <div role="row" class="head" style:grid-template-columns={columns}>
    <div class="gutter"></div>
    {#each cols as c (c.key)}
      <div role="columnheader" class="colhead" aria-label={c.label}>
        {#if c.head.kind === "day"}
          <span class="day" class:today={c.head.today}><span class="dow t-small">{c.head.dow}</span><span class="num">{c.head.num}</span></span>
        {:else}
          <Avatar person={c.head.person ?? c.head.name} size="m" self={c.head.self} />
          <span class="who"><span class="name ellipsis">{c.head.name}</span><span class="t-caption muted">{c.head.sub}</span></span>
          {#if c.head.dot}<span class="dot {c.head.dot}" aria-hidden="true"></span>{/if}
        {/if}
      </div>
    {/each}
  </div>
  {#if hasAllDay}
    <div role="row" class="allday" style:grid-template-columns={columns}>
      <div class="gutter t-caption muted">All day</div>
      {#each cols as c (c.key)}
        <div role="gridcell" class="cell">{#each c.allday as a (a.key)}<span class="chipday t-caption ellipsis {a.look}">{a.title}</span>{/each}</div>
      {/each}
    </div>
  {/if}
  <div class="body" style:grid-template-columns={columns} bind:this={body}>
    <div class="gutter times" aria-hidden="true">
      {#each hours as h (h)}<span class="t-caption muted hour" style:top={pct(h)}>{two(h)}:00</span>{/each}
    </div>
    {#each cols as c, i (c.key)}
      <!-- svelte-ignore a11y_click_events_have_key_events -->
      <div role="gridcell" tabindex="-1" class="col" class:today={c.today} class:pickable={!!onpick} class:drawable={!!ondraw} style:height={`calc((var(--control-l) + var(--space-2)) * ${to - from})`} style:background-size={`100% calc(100% / ${to - from})`}
        onclick={(e) => pick(e, c)} onpointerdown={(e) => down(e, c)} onpointermove={(e) => drag && drawTo(e.clientY, false)} onpointerup={(e) => drawTo(e.clientY, true)}
        data-i={i} data-testid="grid-col">
        {#each c.lanes as l (l.key)}
          <div class="lane" class:bar={l.bar}>
            {#each placed(l) as p (p.item.key)}
              {@const b = p.item}
              {@const box = `top: ${pct(p.s)}; height: ${((p.e - p.s) / (to - from)) * 100}%; left: ${(p.lane / p.lanes) * 100}%; width: ${100 / p.lanes}%`}
              {#if l.bar}
                <span class="ev barev {b.look}" style={box} title={`${b.title}, ${b.time}`}><span class="sr">{b.label}</span></span>
              {:else if b.onselect}
                <button type="button" onclick={(e) => { e.stopPropagation(); b.onselect?.(); }} class="ev {b.look} focus" class:short={p.e - p.s < 0.75}
                  style={box} aria-label={b.label} data-testid="option">
                  <span class="t"><span class="ellipsis">{b.title}</span></span>
                  {#if p.e - p.s >= 0.75 && p.lanes === 1}<span class="time ellipsis">{b.time}</span>{/if}
                </button>
              {:else if b.href}
                <a href={b.href} onclick={(e) => open(e, b.href ?? "")} class="ev {b.look} focus" class:sel={b.selected} class:short={p.e - p.s < 0.75}
                  style={box} data-row={b.key} data-label={b.label} aria-label={b.label} data-testid="event">
                  <span class="t">{#if b.lock}<Icon name="lock" class="icon" />{/if}<span class="ellipsis">{b.title}</span></span>
                  {#if p.e - p.s >= 0.75 && p.lanes === 1}<span class="time ellipsis">{b.time}</span>{/if}
                </a>
              {:else}
                <span class="ev {b.look}" class:short={p.e - p.s < 0.75} style={box} title={`${b.title}, ${b.time}`} data-testid="event">
                  <span class="t">{#if b.lock}<Icon name="lock" class="icon" />{/if}<span class="ellipsis">{b.title}</span></span>
                  {#if p.e - p.s >= 0.75 && p.lanes === 1}<span class="time ellipsis">{b.time}</span>{/if}
                  <span class="sr">{b.label}</span>
                </span>
              {/if}
            {/each}
          </div>
        {/each}
        {#if c.now != null && c.now >= from && c.now <= to}<span class="now" style:top={pct(c.now)} aria-label="Now"></span>{/if}
      </div>
    {/each}
  </div>
</div>

<style>
  .grid { display: flex; flex-direction: column; border-radius: var(--radius-card); background: var(--surface); border: var(--hairline) solid var(--border); overflow: hidden; font-size: var(--caption-size); }
  .head, .allday, .body { display: grid; }
  .head, .allday { border-bottom: var(--hairline) solid var(--divider); }
  .colhead { display: flex; align-items: center; gap: var(--space-3); min-width: 0; padding: var(--space-3); border-left: var(--hairline) solid var(--divider); }
  .day { display: flex; align-items: center; gap: var(--space-2); }
  .dow { color: var(--muted); font-weight: var(--ui-weight); }
  .num {
    min-width: var(--control-xs); height: var(--control-xs); padding: 0 var(--space-1); display: inline-flex; align-items: center; justify-content: center;
    border-radius: var(--radius-pill); font-family: var(--font-display); font-size: var(--ui-size); font-weight: var(--body-strong-weight);
  }
  .today .dow { color: var(--accent); }
  .today .num { background: var(--accent); color: var(--on-accent); }
  .who { display: flex; flex-direction: column; min-width: 0; }
  .name { font-size: var(--small-size); font-weight: var(--body-strong-weight); }
  .dot { margin-left: auto; flex: none; width: var(--dot); height: var(--dot); border-radius: 50%; }
  .gutter { padding: var(--space-2) var(--space-2) var(--space-2) 0; text-align: right; }
  .cell { display: flex; flex-direction: column; gap: var(--space-1); min-width: 0; padding: var(--space-1); border-left: var(--hairline) solid var(--divider); }
  .chipday { padding: var(--space-1) var(--space-2); border-radius: var(--radius-input); font-weight: var(--ui-weight); }
  .times { position: relative; padding: 0; }
  .hour { position: absolute; right: var(--space-2); transform: translateY(-50%); font-variant-numeric: tabular-nums; }
  .col {
    position: relative; min-width: 0;
    display: flex; gap: var(--space-1); padding: 0 var(--space-1); border-left: var(--hairline) solid var(--divider);
    background-image: linear-gradient(to bottom, var(--divider) var(--hairline), transparent var(--hairline));
  }
  .col.today { background-color: var(--surface-focus); }
  .pickable, .drawable { cursor: copy; }
  .drawable { user-select: none; -webkit-user-select: none; }
  button.ev { font: inherit; text-align: left; cursor: pointer; }
  .lane { position: relative; flex: 1 1 0; min-width: 0; }
  .lane.bar { flex: 0 0 var(--space-3); }
  .ev {
    position: absolute; display: flex; flex-direction: column; gap: var(--hairline); min-height: 0; overflow: hidden;
    padding: var(--space-1) var(--space-2); border: var(--hairline) solid transparent; border-radius: var(--radius-input);
    box-shadow: inset 0 0 0 var(--hairline) var(--surface); text-decoration: none; line-height: var(--caption-line);
  }
  a.ev:hover { filter: brightness(.97); }
  .ev.short { padding-top: 0; padding-bottom: 0; justify-content: center; }
  .barev { padding: 0; border-radius: var(--space-1); }
  .t { display: flex; align-items: center; gap: var(--space-1); min-width: 0; font-weight: var(--body-strong-weight); }
  .time { opacity: .85; }
  .sel { box-shadow: 0 0 0 calc(var(--hairline) * 2) var(--ink); }
  .now { position: absolute; left: calc(var(--space-1) * -1); right: 0; height: calc(var(--hairline) * 2); background: var(--status-error-border); z-index: 3; pointer-events: none; }
  .now::before { content: ""; position: absolute; left: 0; top: calc(var(--space-1) * -1); width: var(--space-2); height: var(--space-2); border-radius: 50%; background: var(--status-error-border); }
  .own { background: var(--accent-tint); color: var(--accent-ink); }
  .tent { background: var(--surface); color: var(--ink-2); border: var(--hairline) dashed var(--border-dashed); }
  .priv { background: var(--surface-chip); color: var(--ink-2); }
  .c0 { background: var(--avatar-green); color: var(--avatar-green-ink); }
  .c1 { background: var(--avatar-warm); color: var(--avatar-warm-ink); }
  .c2 { background: var(--avatar-teal); color: var(--avatar-teal-ink); }
  .c3 { background: var(--avatar-blue); color: var(--avatar-blue-ink); }
  .c4 { background: var(--avatar-slate); color: var(--avatar-slate-ink); }
  .pick { background: var(--accent); color: var(--on-accent); border-color: var(--accent); }
  .dot.own { background: var(--accent-tint); }
  .dot.c0 { background: var(--avatar-green-ink); }
  .dot.c1 { background: var(--avatar-warm-ink); }
  .dot.c2 { background: var(--avatar-teal-ink); }
  .dot.c3 { background: var(--avatar-blue-ink); }
  .dot.c4 { background: var(--avatar-slate-ink); }
</style>
