<script lang="ts">
  import Avatar from "../components/Avatar.svelte";
  import Icon from "../components/Icon.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { api, type ApiError, type Message } from "../lib/api";
  import { fullTime, listTime, senderName } from "../lib/format";
  import { announce, go, handle, load, markSeen, nameOf, session } from "../lib/state.svelte";

  let { id, onsent }: { id: string; onsent: (text: string) => void } = $props();

  let msg = $state<Message | null>(null);
  let thread = $state<Message[]>([]);
  let error = $state<ApiError | null>(null);
  let expanded = $state<Record<string, boolean>>({});
  let replying = $state(false);
  let text = $state("");
  let keep = $state(true);
  let sending = $state(false);
  let sendError = $state<ApiError | null>(null);

  // One call after another: Stalwart refuses an account's calls beyond a few at once.
  async function fetchMessage() {
    msg = null;
    thread = [];
    error = null;
    try {
      const m = await api.read(id);
      msg = m;
      if (m.unread) {
        try {
          await api.seen(m.id);
          markSeen(m.id);
        } catch (err) {
          handle(err); // the message still reads fine
        }
      }
      thread = await api.thread(m.threadId);
    } catch (err) {
      error = handle(err);
    }
  }
  $effect(() => {
    void id;
    replying = false;
    expanded = {};
    fetchMessage();
  });

  // The whole conversation, oldest first; the open message alone until the thread arrives.
  const conversation = $derived(msg ? (thread.some((m) => m.id === msg!.id) ? thread : [msg]) : []);
  const who = $derived(msg ? senderName(msg.from) : "");
  const first = $derived(who.split(" ")[0]);
  const people = $derived(new Set(conversation.map((m) => senderName(m.from))).size);

  async function send(e: SubmitEvent) {
    e.preventDefault();
    if (!msg || !text.trim() || sending) return;
    sending = true;
    sendError = null;
    try {
      const sent = await api.reply(msg.id, text);
      if (keep) await api.keep(msg.id);
      text = "";
      replying = false;
      onsent(`Reply to ${who} sent.${keep ? " The conversation is in Keep." : ""}`);
      expanded[sent.id] = true;
      try {
        thread = await api.thread(msg.threadId);
      } catch (err) {
        handle(err); // the reply is sent; the conversation shows it on the next open
      }
      if (keep) load("keep");
    } catch (err) {
      sendError = handle(err);
    } finally {
      sending = false;
    }
  }

  // More actions: where this sender's mail goes from now on, the move-sender of the API.
  let menu = $state<HTMLDetailsElement>();
  const targets = ["inbox", "updates", "receipts"] as const;
  async function moveSender(to: (typeof targets)[number]) {
    if (menu) menu.open = false;
    const addr = msg?.from?.[0]?.email;
    if (!addr) return;
    try {
      await api.moveSender(addr, to);
      announce(`Mail from ${who} goes to ${nameOf(to)} from now on.`);
      for (const s of ["newsenders", ...targets] as const) await load(s);
    } catch (err) {
      const e = handle(err);
      announce(`Fluyo could not move ${who}. Try again in a moment.${e.requestId ? ` Request id ${e.requestId}.` : ""}`);
    }
  }

  function back(e: MouseEvent) {
    e.preventDefault();
    go("/");
  }
</script>

<div class="column column-thread">
  <div class="bar">
    <a href="/" onclick={back} class="back focus"><Icon name="back" />Inbox</a>
    {#if msg}
      <div class="tools">
        <button type="button" class="btn press focus" onclick={() => (replying = true)}><Icon name="reply" />Reply</button>
        {#if msg.from?.[0]?.email}
          <details class="more" bind:this={menu}>
            <summary class="btn icon-btn press focus" aria-label="More actions"><Icon name="more" class="icon-m" /></summary>
            <div class="menu card" role="group" aria-label={`Where mail from ${who} goes`}>
              <span class="t-small muted menu-title">Mail from {who} goes to</span>
              {#each targets as t (t)}
                {@const here = msg.streams?.includes(t)}
                <button type="button" class="item row-hover focus" disabled={here} onclick={() => moveSender(t)}>
                  <Icon name={t} />{nameOf(t)}{#if here}<span class="t-small muted"> · now</span>{/if}
                </button>
              {/each}
            </div>
          </details>
        {/if}
      </div>
    {/if}
  </div>

  {#if error}
    <States title="This conversation did not load" text="Fluyo could not fetch these messages. Nothing is lost. Try again in a moment." art="unplugged" {error} onretry={fetchMessage} action="Back to Inbox" href="/" />
  {:else if !msg}
    <div aria-busy="true" class="stack">
      <div class="bar-skeleton pulse" aria-hidden="true"></div>
      <Skeleton variant="thread" label="Loading the conversation" />
    </div>
  {:else}
    <header class="head">
      <h1 class="t-display-l subject">{msg.subject || "(no subject)"}</h1>
      <p class="t-small muted">{conversation.length} {conversation.length > 1 ? "messages" : "message"} with {people > 1 ? `${people} people` : who}</p>
    </header>

    <div class="stack">
      {#each conversation as m (m.id)}
        {#if m.id === msg.id || expanded[m.id]}
          {@render article(m)}
        {:else}
          <button type="button" class="collapsed card lift focus" onclick={() => (expanded[m.id] = true)} data-testid="collapsed">
            <Avatar person={senderName(m.from)} size="m" />
            <span class="ellipsis"><span class="name">{senderName(m.from)}</span><span class="muted"> · {m.preview}</span></span>
            <span class="t-small muted">{listTime(m.receivedAt, new Date())}</span>
          </button>
        {/if}
      {/each}
    </div>

    {#if replying}
      <form class="composer card focus-within" aria-label={`Reply to ${who}`} onsubmit={send}>
        <div class="to t-ui muted">
          <span>To</span>
          <span class="chip"><Avatar person={who} size="xs" />{who}</span>
        </div>
        <div class="rule"></div>
        <label for="reply-body" class="sr">Message</label>
        <!-- svelte-ignore a11y_autofocus -->
        <textarea id="reply-body" rows="9" class="body focus" bind:value={text} autofocus></textarea>
        {#if sendError}
          <p class="t-small error" role="alert">Couldn't send. Try again in a moment.{#if sendError.requestId} Request id <span class="mono">{sendError.requestId}</span>{/if}</p>
        {/if}
        <div class="actions">
          <button type="submit" class="btn btn-primary btn-l press focus" disabled={sending || !text.trim()}><Icon name="send" />{sending ? "Sending" : "Send"}</button>
          <label class="keep t-small"><input type="checkbox" bind:checked={keep} class="focus" />Move to Keep after sending</label>
          <button type="button" class="btn btn-ghost btn-s press focus discard" onclick={() => { replying = false; text = ""; }}>Discard</button>
        </div>
      </form>
    {:else}
      <button type="button" class="prompt lift focus" onclick={() => (replying = true)}>
        <Avatar person={session.user} size="m" self />
        <span>Reply to {first}</span>
      </button>
    {/if}
  {/if}
</div>

{#snippet article(m: Message)}
  <article class="message card">
    <div class="from">
      <Avatar person={senderName(m.from)} size="xl" />
      <span class="who">
        <span class="t-body-strong">{senderName(m.from)}</span>
        <span class="t-small muted ellipsis">{m.from?.[0]?.email ?? ""}{m.to?.length ? ` · to ${m.to.map((a) => a.name || a.email).join(", ")}` : ""}</span>
      </span>
      <span class="t-small muted">{fullTime(m.receivedAt, new Date())}</span>
    </div>
    <div class="t-body-l text">{m.text}</div>
    {#if m.attachments?.length}
      <div class="files">{#each m.attachments as f (f.name)}<span class="file t-small"><Icon name="attach" />{f.name}</span>{/each}</div>
    {/if}
  </article>
{/snippet}

<style>
  .bar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-3); }
  .tools { display: flex; align-items: center; gap: var(--space-2); }
  .more { position: relative; }
  .more summary { list-style: none; }
  .more summary::-webkit-details-marker { display: none; }
  .icon-btn { width: var(--control-m); padding: 0; }
  .menu {
    position: absolute; right: 0; top: calc(100% + var(--space-2)); z-index: 4; min-width: max-content;
    display: flex; flex-direction: column; padding: var(--space-2); box-shadow: var(--shadow-raised);
  }
  .menu-title { padding: var(--space-2) var(--space-3); }
  .item {
    display: flex; align-items: center; gap: var(--space-3); min-height: var(--control-m); padding: 0 var(--space-3);
    border: var(--hairline) solid transparent; border-radius: var(--radius-input); background: transparent; color: var(--ink);
    font-size: var(--ui-size); text-align: left; cursor: pointer;
  }
  .item[disabled] { color: var(--muted); cursor: default; }
  .bar-skeleton { width: 70%; height: var(--space-8); border-radius: var(--radius-pill); background: var(--divider); }
  .head { display: flex; flex-direction: column; gap: var(--space-2); }
  .subject { text-wrap: balance; }
  .stack { display: flex; flex-direction: column; gap: var(--space-3); }
  .collapsed {
    display: grid; grid-template-columns: var(--avatar-m) minmax(0, 1fr) auto; gap: var(--space-3); align-items: center;
    padding: var(--space-3) var(--space-5); color: var(--ink-2); text-align: left; cursor: pointer; font: inherit;
  }
  .name { font-weight: var(--ui-weight); color: var(--ink); }
  .message { padding: var(--space-7) var(--space-8) var(--space-8); display: flex; flex-direction: column; gap: var(--space-6); }
  .from { display: grid; grid-template-columns: var(--avatar-xl) minmax(0, 1fr) auto; gap: var(--space-3); align-items: center; }
  .who { display: flex; flex-direction: column; min-width: 0; }
  .text { max-width: var(--measure-body); white-space: pre-wrap; overflow-wrap: anywhere; }
  .files { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .file { display: inline-flex; align-items: center; gap: var(--space-2); min-height: var(--control-s); padding: 0 var(--space-3); border-radius: var(--radius-pill); background: var(--surface-chip); color: var(--ink-2); }
  .prompt {
    display: flex; align-items: center; gap: var(--space-3); min-height: calc(var(--control-l) + var(--space-5)); padding: 0 var(--space-5);
    border-radius: var(--radius-card); border: var(--hairline) dashed var(--border-dashed); background: transparent;
    color: var(--muted); font: inherit; text-align: left; cursor: pointer;
  }
  .composer { padding: var(--space-6) var(--space-7); border-color: var(--accent); display: flex; flex-direction: column; gap: var(--space-4); }
  .to { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-3); }
  .chip { display: inline-flex; align-items: center; gap: var(--space-2); padding: var(--space-1) var(--space-3) var(--space-1) var(--space-1); border-radius: var(--radius-pill); background: var(--surface-chip); color: var(--ink); }
  .rule { height: var(--hairline); background: var(--divider); }
  .body {
    width: 100%; padding: var(--space-2); resize: vertical; border: var(--hairline) solid transparent; border-radius: var(--radius-input);
    font-family: inherit; font-size: var(--body-l-size); line-height: var(--body-l-line); color: var(--ink); background: transparent;
  }
  .actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
  .keep { display: inline-flex; align-items: center; gap: var(--space-2); min-height: var(--control-l); color: var(--ink-2); cursor: pointer; }
  .keep input { accent-color: var(--accent); margin: 0; }
  .discard { margin-left: auto; }
  .error { color: var(--status-remind-fg); }
</style>
