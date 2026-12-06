<script lang="ts">
  // To reply, Keep and Remind me, row 6 of the canvas: the pile, what each item allows, and how the pile works.
  import Avatar from "../components/Avatar.svelte";
  import DatePicker from "../components/DatePicker.svelte";
  import Icon from "../components/Icon.svelte";
  import InlineHint from "../components/InlineHint.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { api, type Summary } from "../lib/api";
  import { listTime, senderName } from "../lib/format";
  import { byDue, moment, pileSummary } from "../lib/remind";
  import { announce, cursor, go, handle, lists, load, nameOf, remindFailed, selection } from "../lib/state.svelte";
  import AllKeys from "../components/AllKeys.svelte";

  let { pile }: { pile: "toreply" | "keep" | "remind" } = $props();
  const list = $derived(lists[pile]);
  const name = $derived(nameOf(pile));
  const items = $derived(pile === "remind" ? byDue(list.items) : list.items);
  const now = new Date();

  const copy = {
    toreply: {
      hint: "Messages you want to answer stay together here, so none slip away. They also stay in your Inbox.",
      list: "Waiting for you",
      empty: ["All caught up", "Nothing is waiting for an answer. Enjoy the quiet."],
      steps: [
        ["It gets here", "Choose To reply on any message. It is the pile for what needs an answer from you."],
        ["It stays in view", "Nothing moves: the message also stays in your Inbox."],
        ["It leaves", "Send your reply and it leaves by itself. Choose Done when no answer is needed."],
      ],
    },
    keep: {
      hint: "A place for what you need again: a contract, a booking, a long answer. Kept messages also stay in their stream.",
      list: "Kept",
      empty: ["Nothing kept yet", "Choose Keep on a message you want at hand, or tick Move to Keep after sending when you reply."],
      steps: [
        ["It gets here", "Choose Keep on a message, or tick Move to Keep after sending when you reply."],
        ["It stays", "Until you take it out. Search finds it too."],
        ["It leaves", "Choose Remove from Keep. The message stays where it was, only the pile lets go."],
      ],
    },
    remind: {
      hint: "What you asked to see later waits here, with the time it comes back. Bring one back early whenever you like.",
      list: "Coming back",
      empty: ["No reminders waiting", "Choose Remind me on a message to see it again at a moment that suits you."],
      steps: [
        ["It gets here", "Choose Remind me on a message and pick a moment. It leaves your Inbox right away."],
        ["It waits", "Here, in the order it comes back. Change the time if your plans move."],
        ["It comes back", "At its moment it returns to the top of your Inbox under Back for you. Bring back now does it early."],
      ],
    },
  };

  let busy = $state("");
  let changing = $state("");

  // Takes m off the pile; Undo puts it back.
  async function done(m: Summary) {
    busy = m.id;
    const who = senderName(m.from);
    try {
      if (pile === "remind") {
        await api.unremind(m.id);
        announce(`${who}'s message is back in your Inbox.`);
        await load("inbox");
      } else {
        await api.pile(pile === "toreply" ? "to-reply" : "keep", m.id, false);
        const p = pile;
        announce(p === "toreply" ? `${who}'s message is off To reply.` : `${who}'s message is out of Keep.`, async () => {
          try {
            await api.pile(p === "toreply" ? "to-reply" : "keep", m.id, true);
          } catch (err) {
            handle(err);
          }
          await load(p);
        });
      }
      await load(pile);
    } catch (err) {
      const e = handle(err);
      announce(`Fluyo could not change ${name}. Try again in a moment.${e.requestId ? ` Request id ${e.requestId}.` : ""}`);
    } finally {
      busy = "";
    }
  }

  async function retime(m: Summary, at: Date) {
    busy = m.id;
    try {
      await api.remind(m.id, at);
      changing = "";
      announce(`${senderName(m.from)}'s message comes back ${moment(at, new Date())}.`);
      await load("remind");
    } catch (err) {
      remindFailed(err, "change the time");
    } finally {
      busy = "";
    }
  }

  function tick(id: string, on: boolean) {
    selection.ids = on ? [...selection.ids, id] : selection.ids.filter((x) => x !== id);
  }

  function open(e: MouseEvent, href: string) {
    if (e.metaKey || e.ctrlKey || e.shiftKey) return;
    e.preventDefault();
    go(href);
  }
</script>

<div class="column">
  <header class="head">
    <h1 class="t-display-xl page-title">{name}</h1>
    <div class="sub">{#if items.length}<p class="muted">{pileSummary(pile, items, now)}</p>{/if}<AllKeys /></div>
  </header>

  <InlineHint title={name} text={copy[pile].hint} />

  {#if list.error}
    <States title={`${name} did not load`} text="Fluyo could not reach the mail server. Your mail is safe. Try again in a moment." error={list.error} onretry={() => load(pile)} action="Back to Inbox" href="/" />
  {:else if list.loading && !items.length}
    <section aria-busy="true" class="group">
      <h2 class="section-title">{copy[pile].list}</h2>
      <Skeleton label={`Loading ${name}`} />
    </section>
  {:else if !items.length}
    <States title={copy[pile].empty[0]} text={copy[pile].empty[1]} art="letter" action="Back to Inbox" href="/" />
  {:else}
    <section aria-labelledby="pile-list" class="group">
      <h2 id="pile-list" class="section-title">{copy[pile].list}</h2>
      <div class="card">
        {#each items as m, i (m.id)}
          {@const href = `/message/${encodeURIComponent(m.id)}`}
          <div class="item" class:first={i === 0} class:sel={cursor.id === m.id} class:checked={selection.ids.includes(m.id)} data-row={m.id} data-label={`${senderName(m.from)}, ${m.subject || "(no subject)"}`} data-testid="pile-item">
            <label class="pick" class:on={selection.ids.length > 0}>
              <input type="checkbox" class="focus" checked={selection.ids.includes(m.id)} onchange={(e) => tick(m.id, e.currentTarget.checked)} data-testid="select-row" /><span class="sr">Select the conversation with {senderName(m.from)}</span>
            </label>
            <a {href} onclick={(e) => open(e, href)} class="link focus">
              <Avatar person={senderName(m.from)} />
              <span class="text">
                <span class="t-body-strong">{senderName(m.from)}</span>
                <span class="ellipsis">{m.subject || "(no subject)"} <span class="muted">· {m.preview}</span></span>
                {#if m.remindAt}<span class="t-small muted">Comes back {moment(new Date(m.remindAt), now)}</span>{/if}
              </span>
              <span class="t-small muted time">{#if m.hasAttachment}<span class="clip" data-testid="has-file"><Icon name="attach" /><span class="sr">Has a file, </span></span>{/if}{listTime(m.receivedAt, now)}</span>
            </a>
            <div class="actions">
              {#if pile === "toreply"}
                <a href={`/reply/${encodeURIComponent(m.id)}`} onclick={(e) => open(e, `/reply/${encodeURIComponent(m.id)}`)} class="btn btn-primary btn-s press focus"><Icon name="reply" />Reply</a>
              {/if}
              {#if pile === "remind"}
                <button type="button" class="btn btn-s press focus" disabled={busy === m.id} onclick={() => done(m)}>Bring back now</button>
                <span class="anchor">
                  <button type="button" class="btn btn-ghost btn-s press focus" aria-expanded={changing === m.id} onclick={() => (changing = changing === m.id ? "" : m.id)}><Icon name="remind" />Change time</button>
                  {#if changing === m.id}
                    <div class="pop"><DatePicker busy={busy === m.id} onpick={(at) => retime(m, at)} oncancel={() => (changing = "")} /></div>
                  {/if}
                </span>
              {:else}
                <button type="button" class="btn btn-s press focus" disabled={busy === m.id} onclick={() => done(m)}><Icon name="check" />{pile === "toreply" ? "Done" : "Remove from Keep"}</button>
              {/if}
            </div>
          </div>
        {/each}
      </div>
    </section>
  {/if}

  <section aria-labelledby="pile-how" class="group">
    <h2 id="pile-how" class="section-title">How {name} works</h2>
    <div class="steps">
      {#each copy[pile].steps as [title, text], i (title)}
        <div class="step card">
          <span class="t-body-strong step-title"><span class="n t-small" aria-hidden="true">{i + 1}</span>{title}</span>
          <span class="t-small ink-2">{text}</span>
        </div>
      {/each}
    </div>
  </section>
</div>

<style>
  .head { display: flex; flex-direction: column; gap: var(--space-1); }
  .group { display: flex; flex-direction: column; gap: var(--space-3); }
  .item { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3) var(--space-4); padding: var(--space-4) var(--space-5); border-top: var(--hairline) solid var(--divider); }
  .item.first { border-top-color: transparent; }
  .item.checked { background: var(--surface-focus); }
  /* The checkbox of a row, as in the streams: on hover, on focus and while any row is ticked. */
  .pick { flex: none; display: flex; align-items: center; justify-content: center; width: var(--control-l); height: var(--control-l); margin: calc(var(--space-2) * -1) calc(var(--space-2) * -1) calc(var(--space-2) * -1) calc(var(--space-3) * -1); opacity: 0; cursor: pointer; }
  .pick input { width: var(--icon-s); height: var(--icon-s); margin: 0; accent-color: var(--accent); cursor: pointer; }
  .item:hover .pick, .pick:focus-within, .pick.on, .checked .pick { opacity: 1; }
  @media (hover: none) { .pick { opacity: 1; } }
  @media (hover: hover) {
    .item.sel { background: var(--surface-focus); box-shadow: inset 0 0 0 calc(var(--hairline) * 2) var(--accent); }
    .item.sel .link.focus:focus-visible { border-color: transparent !important; box-shadow: none; }
  }
  .sub { display: flex; flex-wrap: wrap; align-items: baseline; gap: var(--space-2) var(--space-6); }
  .link {
    flex: 1 1 calc(var(--pile-min) - var(--control-l)); min-width: 0; display: grid; grid-template-columns: var(--avatar-l) minmax(0, 1fr) auto; gap: var(--space-4); align-items: start;
    border: var(--hairline) solid transparent; border-radius: var(--radius-input); color: var(--ink); text-decoration: none;
  }
  .link:hover { color: var(--ink); }
  .text { display: flex; flex-direction: column; gap: var(--space-1); min-width: 0; }
  .time { display: inline-flex; align-items: center; gap: var(--space-1); white-space: nowrap; }
  .clip { display: inline-flex; }
  .actions { margin-left: auto; display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .anchor { position: relative; }
  .pop { position: absolute; right: 0; top: calc(100% + var(--space-2)); z-index: 4; }
  .steps { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(var(--step-basis), 100%), 1fr)); gap: var(--space-4); }
  .step { display: flex; flex-direction: column; gap: var(--space-2); padding: var(--space-5); }
  .step-title { display: flex; align-items: center; gap: var(--space-3); }
  .n { display: flex; align-items: center; justify-content: center; width: var(--avatar-s); height: var(--avatar-s); border-radius: var(--radius-pill); background: var(--accent-tint); color: var(--accent-ink); }
  .ink-2 { color: var(--ink-2); }
</style>
