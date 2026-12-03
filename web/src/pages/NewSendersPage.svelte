<script lang="ts">
  import Avatar from "../components/Avatar.svelte";
  import Icon from "../components/Icon.svelte";
  import InlineHint from "../components/InlineHint.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { api, type Decision, type Stream } from "../lib/api";
  import { listTime, senderName } from "../lib/format";
  import { announce, go, handle, lists, load } from "../lib/state.svelte";
  import { decidedToday, decisionLabel, decisionText, waiting, type Decided, type Waiting } from "../lib/triage";

  // New senders, row 2 of the canvas: each sender once, with their first message and the four decisions.
  const list = $derived(lists.newsenders);
  const senders = $derived(waiting(list.items));
  const now = new Date();
  const streamOf: Partial<Record<Decision, Stream>> = { in: "inbox", updates: "updates", receipts: "receipts" };
  const keys: Record<string, Decision> = { y: "in", u: "updates", e: "receipts", x: "block" };

  let busy = $state<Record<string, boolean>>({});
  let today = $state<Decided[]>([]);

  async function loadToday() {
    try {
      const midnight = new Date(now.getFullYear(), now.getMonth(), now.getDate());
      const [decides, undecides] = await Promise.all([api.audit("decide-sender", midnight), api.audit("undecide-sender", midnight)]);
      today = decidedToday(decides, undecides);
    } catch (err) {
      handle(err); // the list of today's decisions is extra; New senders works without it
    }
  }
  $effect(() => {
    if (!list.loading && !senders.length) loadToday();
  });

  async function decide(w: Waiting, d: Decision) {
    if (busy[w.addr]) return;
    busy[w.addr] = true;
    const name = senderName(w.first.from);
    try {
      await api.decide(w.addr, d);
      lists.newsenders.items = lists.newsenders.items.filter((m) => m.from?.[0]?.email?.toLowerCase() !== w.addr);
      announce(`Mail from ${name} ${decisionText[d]} from now on.`, () => undo(w.addr, name, d));
      const s = streamOf[d];
      if (s) await load(s);
    } catch (err) {
      const e = handle(err);
      announce(`Fluyo could not save that for ${name}. Try again in a moment.${e.requestId ? ` Request id ${e.requestId}.` : ""}`);
    } finally {
      busy[w.addr] = false;
    }
  }

  async function undo(addr: string, name: string, d: Decision) {
    try {
      await api.undecide(addr);
      announce(`Mail from ${name} waits in New senders again.`);
      await load("newsenders");
      const s = streamOf[d];
      if (s) await load(s);
    } catch (err) {
      handle(err);
      announce(`Fluyo could not undo that for ${name}. Try again in a moment.`);
    }
  }

  function key(e: KeyboardEvent, w: Waiting) {
    const d = keys[e.key];
    if (!d || e.metaKey || e.ctrlKey || e.altKey || e.target !== e.currentTarget) return;
    e.preventDefault();
    decide(w, d);
  }

  function open(e: MouseEvent, id: string) {
    e.preventDefault();
    go(`/message/${encodeURIComponent(id)}`);
  }
</script>

<div class="column">
  <header class="head">
    <h1 class="t-display-xl page-title">New senders</h1>
    <p class="muted intro">People writing to you for the first time. Say where their mail goes, once.</p>
  </header>

  <InlineHint title="New senders" text="First mail from someone new waits here. You decide once, and Fluyo remembers." />

  {#if list.error}
    <States title="New senders did not load" text="Fluyo could not reach the mail server. Your mail is safe. Try again in a moment." error={list.error} onretry={() => load("newsenders")} action="Back to Inbox" href="/" />
  {:else if list.loading && !list.items.length}
    <section aria-busy="true" class="group">
      <h2 class="section-title">Senders waiting</h2>
      <Skeleton label="Loading New senders" />
    </section>
  {:else if senders.length}
    <section aria-labelledby="waiting-h" class="group">
      <h2 id="waiting-h" class="section-title">{senders.length === 1 ? "1 sender waiting" : `${senders.length} senders waiting`}</h2>
      <p class="sr">Keys on a sender: y lets in, u sends to Updates, e to Receipts, x blocks.</p>
      {#each senders as w (w.addr)}
        {@const name = senderName(w.first.from)}
        <!-- The card takes focus so the TUI's keys decide on the sender it shows. -->
        <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
        <article class="sender card focus" tabindex="0" aria-label={`${name}, ${w.addr}`} aria-busy={busy[w.addr] || undefined} onkeydown={(e) => key(e, w)} data-testid="sender">
          <Avatar person={name} size="xl" />
          <div class="body">
            <div class="text">
              <div class="line">
                <a href={`/message/${encodeURIComponent(w.first.id)}`} onclick={(e) => open(e, w.first.id)} class="name focus">{name}</a>
                <span class="t-small muted ellipsis">{w.addr}{w.count > 1 ? ` · ${w.count} messages` : ""}</span>
                <span class="t-small muted when">{listTime(w.first.receivedAt, now)}</span>
              </div>
              <span class="subject">{w.first.subject || "(no subject)"}</span>
              <span class="muted snippet">{w.first.preview}</span>
            </div>
            <div class="decide">
              <button type="button" class="btn btn-primary press focus" disabled={busy[w.addr]} onclick={() => decide(w, "in")}><Icon name="check" />Let in</button>
              <button type="button" class="btn press focus" disabled={busy[w.addr]} onclick={() => decide(w, "updates")}><Icon name="updates" />Updates</button>
              <button type="button" class="btn press focus" disabled={busy[w.addr]} onclick={() => decide(w, "receipts")}><Icon name="receipts" />Receipts</button>
              <button type="button" class="btn btn-ghost press focus block" disabled={busy[w.addr]} onclick={() => decide(w, "block")}><Icon name="block" />Block</button>
            </div>
          </div>
        </article>
      {/each}
    </section>
  {:else}
    <States title="That is everyone" art="letter" text="Every new sender has a place. When someone new writes, they wait here for you." />
    {#if today.length}
      <section aria-labelledby="today-h" class="group today">
        <h2 id="today-h" class="section-title">Decided today</h2>
        <div class="card">
          {#each today as d (d.addr)}
            <div class="decided">
              <Avatar person={d.addr} size="s" />
              <span class="t-body-strong ellipsis">{d.addr}</span>
              <span class="muted t-ui">{decisionLabel[d.decision]}</span>
              {#if d.agent}<span class="t-small muted">by {d.agent}</span>{/if}
            </div>
          {/each}
        </div>
      </section>
    {/if}
  {/if}
</div>

<style>
  .head { display: flex; flex-direction: column; gap: var(--space-2); }
  .intro { max-width: var(--measure-text); }
  .group { display: flex; flex-direction: column; gap: var(--space-3); }
  .sender { display: grid; grid-template-columns: var(--avatar-xl) minmax(0, 1fr); gap: var(--space-4); padding: var(--space-6); }
  .body { display: flex; flex-direction: column; gap: var(--space-4); min-width: 0; }
  .text { display: flex; flex-direction: column; gap: var(--space-1); min-width: 0; }
  .line { display: flex; flex-wrap: wrap; align-items: baseline; gap: var(--space-1) var(--space-3); min-width: 0; }
  .name { font-weight: var(--body-strong-weight); color: var(--ink); text-decoration: none; border: var(--hairline) solid transparent; border-radius: var(--radius-input); }
  .when { margin-left: auto; white-space: nowrap; }
  .subject { font-weight: var(--ui-weight); }
  .snippet { display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
  .decide { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .block { margin-left: auto; }
  .today { max-width: var(--today-max); width: 100%; margin: 0 auto; }
  .decided { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-1) var(--space-3); padding: var(--space-3) var(--space-5); }
  .decided + .decided { border-top: var(--hairline) solid var(--divider); }
</style>
