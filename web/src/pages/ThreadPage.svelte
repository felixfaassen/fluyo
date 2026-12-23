<script lang="ts">
  import { tick } from "svelte";
  import Avatar from "../components/Avatar.svelte";
  import DatePicker from "../components/DatePicker.svelte";
  import Icon from "../components/Icon.svelte";
  import MailArticle from "../components/MailArticle.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import StatusPill from "../components/StatusPill.svelte";
  import MoveMenu from "../components/MoveMenu.svelte";
  import SearchChip from "../components/SearchChip.svelte";
  import SignatureLine from "../components/SignatureLine.svelte";
  import { api, ApiError, type Action, type Address, type Attachment, type Folder, type Message } from "../lib/api";
  import { parseAddresses, replyTargets, unreadFrom } from "../lib/manage";
  import { andList, folded, fullTime, listTime, senderName, shortName } from "../lib/format";
  import { offerLinks } from "../lib/offer";
  import { moment, nextInPile } from "../lib/remind";
  import { act, announce, go, handle, here, lists, load, markSeen, nameOf, refresh, remindFailed, route, session, undo } from "../lib/state.svelte";

  /** An invitation travels as a text/calendar part (or an .ics file) in the mail. */
  // An Office attachment opens after it is saved to the drive (Drive canvas row 8); the dialog loads as a chunk of its own.
  const office = /\.(docx?|odt|rtf|xlsx?|ods|pptx?|odp)$/i;
  let attaching = $state<{ file: Attachment; subject: string } | null>(null);
  const isInvite = (a: Attachment) => a.type.toLowerCase().startsWith("text/calendar") || /\.ics$/i.test(a.name);

  // focus is the focused reply mode of To reply: one message at a time with the reply box open;
  // after sending, the message leaves To reply and the next one opens. trash shows the conversation's
  // messages in the trash, opened from the Trash view.
  let { id, onsent, focus = false, trash = false }: { id: string; onsent: (text: string) => void; focus?: boolean; trash?: boolean } = $props();

  let msg = $state<Message | null>(null);
  let thread = $state<Message[]>([]);
  // Who a reply at the end goes to: everyone in the conversation but the user.
  let to = $state<Address[]>([]);
  let cc = $state<Address[]>([]);
  let error = $state<ApiError | null>(null);
  let expanded = $state<Record<string, boolean>>({});
  let unfolded = $state(false);
  let sentTo = $state<{ id: string; text: string } | null>(null);
  let replying = $state(false);
  let text = $state("");
  let keep = $state(true);
  let sending = $state(false);
  let sendError = $state<ApiError | null>(null);
  // What the composer writes: a reply at the end, a reply to one message (from its menu) or a forward.
  let mode = $state<{ kind: "reply" } | { kind: "one" | "forward"; m: Message }>({ kind: "reply" });
  let fwdTo = $state("");
  let fwdSubject = $state("");
  let noTo = $state(false);

  // One call after another: Stalwart refuses an account's calls beyond a few at once.
  async function fetchMessage() {
    msg = null;
    thread = [];
    error = null;
    try {
      const m = await api.read(id);
      msg = m;
      await fetchThread(m.threadId);
      // Opening reads the whole conversation.
      if (thread.some((x) => x.unread) || m.unread) {
        try {
          await api.seen(m.id);
          markSeen(m.id);
          for (const x of thread) x.unread = false;
        } catch (err) {
          handle(err); // the conversation still reads fine
        }
      }
    } catch (err) {
      error = handle(err);
    }
  }
  async function fetchThread(threadId: string) {
    const t = await api.thread(threadId, trash);
    [thread, to, cc] = [t.items, t.to ?? [], t.cc ?? []];
  }
  $effect(() => {
    void id;
    // r on a list row opens the conversation with the reply at the end open.
    replying = focus || here.reply;
    here.reply = false;
    mode = { kind: "reply" };
    picking = false;
    expanded = {};
    unfolded = false;
    sentTo = null;
    fetchMessage();
  });

  // The whole conversation, oldest first; the open message alone until the thread arrives.
  const conversation = $derived(msg ? (thread.some((m) => m.id === msg!.id) ? thread : [msg]) : []);
  const newest = $derived(conversation[conversation.length - 1]);
  const who = $derived(msg ? senderName(msg.from) : "");
  // Everyone a reply goes to, by first name: "Ruben and Marloes".
  const recipients = $derived(to.length ? andList([...to, ...cc].map(shortName)) : who.split(" ")[0]);
  // Everyone in the conversation but the user, by full name: "Ruben de Wit and Marloes Visser".
  const people = $derived(to.length ? andList([...to, ...cc].map((a) => a.name || a.email)) : who);
  const toLine = $derived(to.length ? to : (msg?.from ?? []));
  // The fold stops before the opened message, which may sit before the user's own later replies.
  const at = $derived(conversation.findIndex((m) => m.id === msg?.id));
  const hidden = $derived.by(() => {
    const n = unfolded ? 0 : Math.min(folded(conversation.length), Math.max(0, at - 1));
    return n >= 2 ? n : 0; // a fold of one message hides nothing worth folding
  });

  // The composer's recipients: everyone in the conversation, or those of the one message replied to.
  const one = $derived(mode.kind === "one" ? replyTargets(mode.m, session.user) : null);
  const composeTo = $derived(one ? one.to : toLine);
  const composeCc = $derived(one ? one.cc : cc);
  const composeNames = $derived(one ? andList([...one.to, ...one.cc].map(shortName)) : recipients);

  function compose(kind: "reply" | "one" | "forward", m?: Message, e?: Event) {
    const menu = (e?.currentTarget as HTMLElement | undefined)?.closest("details");
    if (menu) menu.open = false;
    mode = kind === "reply" || !m ? { kind: "reply" } : { kind, m };
    if (kind === "forward" && m) [fwdTo, fwdSubject] = ["", /^fwd?:/i.test(m.subject) ? m.subject : `Fwd: ${m.subject}`];
    sendError = null;
    noTo = false;
    replying = true;
  }
  // The signature choice for this reply or forward only; undefined follows the person's setting.
  let sign = $state<boolean | undefined>();
  function discard() {
    replying = false;
    text = "";
    sign = undefined;
    mode = { kind: "reply" };
  }

  async function forward(m: Message) {
    const to = parseAddresses(fwdTo);
    noTo = !to.length;
    if (noTo) return;
    sending = true;
    sendError = null;
    try {
      await api.forward(m.id, { to, subject: fwdSubject, text, signature: sign });
      discard();
      onsent(`Forwarded to ${andList(to.map(shortName))}.`);
    } catch (err) {
      sendError = handle(err);
    } finally {
      sending = false;
    }
  }

  async function send(e: SubmitEvent) {
    e.preventDefault();
    if (!msg || sending) return;
    if (mode.kind === "forward") return forward(mode.m);
    if (!text.trim()) return;
    sending = true;
    sendError = null;
    const recipients = composeNames;
    try {
      const sent = await api.reply(mode.kind === "one" ? mode.m.id : newest.id, text, true, sign);
      if (keep) await api.keep(msg.id);
      discard();
      onsent(`Reply sent to ${recipients}.${keep ? " The conversation is in Keep." : ""}`);
      if (focus) {
        await next(msg.id);
        return;
      }
      expanded[sent.id] = true;
      sentTo = { id: sent.id, text: `Sent to ${recipients}.${keep ? " The conversation is in Keep." : ""}` };
      try {
        await fetchThread(msg.threadId);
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

  // Focused reply: take the answered message off To reply and open the next one in the pile.
  async function next(done: string) {
    const before = lists.toreply.items.map((m) => m.id);
    try {
      await api.pile("to-reply", done, false);
    } catch (err) {
      handle(err); // the reply is sent; the message stays on To reply
    }
    await load("toreply");
    if (keep) load("keep");
    const left = lists.toreply.items.map((m) => m.id);
    const after = nextInPile(before, done, left);
    if (after) go(`/reply/${encodeURIComponent(after)}`);
    else {
      go("/stream/toreply");
      onsent(`Reply to ${who} sent. That was the last one on To reply.`);
    }
  }
  const position = $derived.by(() => {
    const ids = lists.toreply.items.map((m) => m.id);
    const i = ids.indexOf(id);
    return i < 0 ? "" : `${i + 1} of ${ids.length} on To reply`;
  });

  // Triage on the conversation: To reply and Keep toggle, Remind me takes it out until a moment.
  const on = (s: "toreply" | "keep" | "remind") => conversation.some((m) => m.streams?.includes(s));
  let picking = $state(false);
  let triaging = $state(false);
  async function toggle(s: "toreply" | "keep") {
    if (!msg || triaging) return;
    triaging = true;
    const set = !on(s);
    try {
      await api.pile(s === "toreply" ? "to-reply" : "keep", msg.id, set);
      for (const m of new Set([msg, ...conversation])) m.streams = set ? [...(m.streams ?? []), s] : (m.streams ?? []).filter((x) => x !== s);
      announce(set ? `Added to ${nameOf(s)}.` : `Taken out of ${nameOf(s)}.`);
      await load(s);
    } catch (err) {
      const e = handle(err);
      announce(`Fluyo could not change ${nameOf(s)}. Try again in a moment.${e.requestId ? ` Request id ${e.requestId}.` : ""}`);
    } finally {
      triaging = false;
    }
  }
  async function reload() {
    for (const s of ["inbox", "remind", ...(msg?.streams ?? [])] as const) await load(s);
  }
  async function remind(at: Date) {
    if (!msg || triaging) return;
    triaging = true;
    const m = msg;
    try {
      await api.remind(m.id, at);
      picking = false;
      announce(`The conversation with ${who} comes back ${moment(at, new Date())}.`, async () => {
        try {
          await api.unremind(m.id);
        } catch (err) {
          handle(err);
        }
        await reload();
      });
      go("/");
      await reload();
    } catch (err) {
      remindFailed(err);
    } finally {
      triaging = false;
    }
  }
  async function bringBack() {
    if (!msg || triaging) return;
    triaging = true;
    try {
      await api.unremind(msg.id);
      for (const m of new Set([msg, ...conversation])) if (m.streams?.includes("remind")) m.streams = [...m.streams.filter((x) => x !== "remind"), "inbox"];
      announce(`The conversation with ${who} is back in your Inbox.`);
      await reload();
    } catch (err) {
      const e = handle(err);
      announce(`Fluyo could not bring it back. Try again in a moment.${e.requestId ? ` Request id ${e.requestId}.` : ""}`);
    } finally {
      triaging = false;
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

  // Actions on the whole conversation; afterwards the list it came from shows again.
  // Opened from the reading view of Updates (?from=reading): back goes there.
  const reading = $derived(new URLSearchParams(route.search).get("from") === "reading");
  const backHref = $derived(trash ? "/stream/trash" : focus ? "/stream/toreply" : reading ? "/stream/updates?view=reading" : "/");
  let acting = $state(false);
  let moving = $state(false);
  async function conversationAct(a: Action, f?: Folder) {
    if (!msg || acting) return;
    if (menu) menu.open = false;
    acting = true;
    if (await act(a, [msg], f)) go(backHref);
    acting = false;
  }

  // Actions on one message, from its menu.
  function closeMenu(e: Event) {
    const d = (e.currentTarget as HTMLElement).closest("details");
    if (d) d.open = false;
  }
  async function deleteOne(m: Message, e: Event) {
    closeMenu(e);
    try {
      const before = await api.deleteMessage(m.id);
      thread = thread.filter((x) => x.id !== m.id);
      if (msg?.id === m.id) msg = thread.at(-1) ?? null;
      const t = m.threadId;
      announce("Message deleted. The rest of the conversation stays.", async () => {
        await undo(before);
        try {
          await fetchThread(t);
          if (!msg) msg = thread.at(-1) ?? null;
        } catch (err) {
          handle(err);
        }
      });
      if (!msg) go(backHref);
      void refresh();
    } catch (err) {
      const x = handle(err);
      announce(`Fluyo could not delete that message. Try again in a moment.${x.requestId ? ` Request id ${x.requestId}.` : ""}`);
    }
  }
  async function unreadOne(m: Message, e: Event) {
    closeMenu(e);
    try {
      const before = await api.unreadFrom(m.id);
      const ids = unreadFrom(conversation, m.id, session.user);
      for (const x of conversation) if (ids.includes(x.id)) x.unread = true;
      for (const s of Object.values(lists)) for (const x of s.items) if (x.threadId === m.threadId) x.unread = true;
      announce(`Marked unread from ${shortName(m.from?.[0] ?? { email: "" })}’s message of ${listTime(m.receivedAt, new Date())}. Your own replies stay read.`, async () => {
        await undo(before);
        for (const x of conversation) x.unread = false;
      });
    } catch (err) {
      const x = handle(err);
      announce(`Fluyo could not mark that unread. Try again in a moment.${x.requestId ? ` Request id ${x.requestId}.` : ""}`);
    }
  }

  // The keys on the open conversation, for App's key handler; the trash only restores.
  $effect(() => {
    const live = (f: () => void) => () => msg && !trash && f();
    here.thread = {
      r: live(() => !replying && compose("reply")),
      t: live(() => toggle("toreply")),
      p: live(() => toggle("keep")),
      a: live(() => conversationAct("archive")),
      d: live(() => conversationAct("delete")),
      U: live(() => conversationAct("unread")),
      v: live(() => {
        if (!menu) return;
        moving = true;
        menu.open = true;
        void tick().then(() => menu?.querySelector<HTMLElement>("[role=menuitem]")?.focus());
      }),
    };
    return () => (here.thread = null);
  });

  function back(e: MouseEvent) {
    e.preventDefault();
    go(backHref);
  }
</script>

<div class="column column-thread">
  <div class="bar">
    <a href={backHref} onclick={back} class="back focus" data-back><Icon name="back" />{trash ? "Trash" : focus ? "To reply" : reading ? "Updates" : "Inbox"}</a>
    {#if focus && position}<span class="t-small muted">{position}</span>{/if}
    {#if msg && trash}
      <div class="tools"><button type="button" class="btn btn-s press focus" disabled={acting} onclick={() => conversationAct("restore")}><Icon name="restore" />Restore</button></div>
    {:else if msg}
      <div class="tools" role="group" aria-label="Triage">
        <button type="button" class="btn btn-s press focus" aria-pressed={on("toreply")} class:pressed={on("toreply")} disabled={triaging} onclick={() => toggle("toreply")}><Icon name="toreply" />To reply</button>
        <button type="button" class="btn btn-s press focus" aria-pressed={on("keep")} class:pressed={on("keep")} disabled={triaging} onclick={() => toggle("keep")}><Icon name="keep" />Keep</button>
        {#if on("remind")}
          <button type="button" class="btn btn-s press focus" disabled={triaging} onclick={bringBack}><Icon name="remind" />Bring back now</button>
        {:else}
          <span class="anchor">
            <button type="button" class="btn btn-s press focus" aria-expanded={picking} onclick={() => (picking = !picking)}><Icon name="remind" />Remind me</button>
            {#if picking}<div class="pop"><DatePicker busy={triaging} onpick={remind} oncancel={() => (picking = false)} /></div>{/if}
          </span>
        {/if}
        <button type="button" class="btn btn-s icon-btn press focus" aria-label="Archive" title="Archive" disabled={acting} onclick={() => conversationAct("archive")}><Icon name="archive" class="icon-m" /></button>
        <button type="button" class="btn btn-s icon-btn press focus" aria-label="Delete" title="Delete" disabled={acting} onclick={() => conversationAct("delete")}><Icon name="trash" class="icon-m" /></button>
        <details class="menu-anchor" bind:this={menu} ontoggle={() => !menu?.open && (moving = false)}>
          <summary class="btn btn-s icon-btn press focus" aria-label="More actions"><Icon name="more" class="icon-m" /></summary>
          {#if moving}
            <MoveMenu onpick={(f) => conversationAct("move", f)} />
          {:else}
            <div class="menu card" role="menu" aria-label="More actions">
              <button type="button" role="menuitem" class="menu-item row-hover focus" disabled={acting} onclick={() => conversationAct("unread")}><Icon name="unread" />Mark unread</button>
              <button type="button" role="menuitem" class="menu-item row-hover focus" onclick={(e) => { e.preventDefault(); moving = true; }}><Icon name="folder" />Move to a folder</button>
              <button type="button" role="menuitem" class="menu-item row-hover focus" disabled={acting} onclick={() => conversationAct("spam")}><Icon name="spam" />Mark as spam</button>
              {#if msg.from?.[0]?.email}
                <span class="menu-line" role="separator"></span>
                <span class="t-small menu-title" role="presentation">Mail from {who} goes to</span>
                {#each targets as t (t)}
                  {@const here = msg.streams?.includes(t)}
                  <button type="button" role="menuitemradio" aria-checked={here} class="menu-item row-hover focus" disabled={here} onclick={() => moveSender(t)}>
                    <Icon name={t} />{nameOf(t)}{#if here}<span class="t-small muted"> · now</span>{/if}
                  </button>
                {/each}
              {/if}
            </div>
          {/if}
        </details>
      </div>
    {/if}
    <SearchChip />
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
      <p class="t-small muted meta">
        {conversation.length} {conversation.length > 1 ? "messages" : "message"} with {people}
        {#if on("toreply")}<StatusPill kind="toreply" />{:else if on("keep")}<StatusPill kind="keep" />{/if}
      </p>
    </header>

    <div class="stack">
      {#each conversation as m, i (m.id)}
        {#if i === 1 && hidden}
          <button type="button" class="fold t-small press focus" onclick={() => (unfolded = true)} data-testid="fold">{hidden} earlier messages</button>
        {/if}
        {#if i === 0 || i > hidden}
          {#if m === newest || m.id === msg.id || expanded[m.id]}
            {@render article(m)}
            {#if sentTo?.id === m.id}<p class="t-small muted" data-testid="sent-to">{sentTo.text}</p>{/if}
          {:else}
            <div class="collapsed card lift">
              <button type="button" class="expand focus" onclick={() => (expanded[m.id] = true)} data-testid="collapsed">
                <Avatar person={senderName(m.from)} size="m" />
                <span class="ellipsis">{#if m.unread}<span class="dot" aria-hidden="true"></span><span class="sr">Unread. </span>{/if}<span class="name">{senderName(m.from)}</span><span class="muted">&nbsp;· {m.preview}</span></span>
                <span class="t-small muted">{listTime(m.receivedAt, new Date())}</span>
              </button>
              {@render messageMenu(m)}
            </div>
          {/if}
        {/if}
      {/each}
    </div>

    {#if replying}
      <form class="composer card focus-within" aria-label={mode.kind === "forward" ? "Forward" : `Reply to ${composeNames}`} onsubmit={send} data-testid="composer">
        {#if mode.kind === "forward"}
          <label class="to t-ui muted">
            <span>To</span>
            <!-- svelte-ignore a11y_autofocus -->
            <input class="field focus" type="text" bind:value={fwdTo} placeholder="Name or address, comma between them" autocomplete="email" autofocus aria-invalid={noTo} data-testid="forward-to" />
          </label>
          {#if noTo}<p class="t-small error" role="alert">Add the address to forward to.</p>{/if}
          <div class="rule"></div>
          <label class="to t-ui muted"><span>Subject</span><input class="field focus" type="text" bind:value={fwdSubject} /></label>
        {:else}
          <div class="to t-ui muted">
            <span>To</span>
            {#each composeTo as a (a.email)}
              <span class="chip"><Avatar person={a.name || a.email} size="xs" />{a.name || a.email}</span>
            {/each}
            {#if composeCc.length}
              <span>Cc</span>
              {#each composeCc as a (a.email)}<span class="chip"><Avatar person={a.name || a.email} size="xs" />{a.name || a.email}</span>{/each}
            {/if}
          </div>
          {#if mode.kind === "one"}
            <p class="quote t-small" data-testid="reply-quote">Replying to {senderName(mode.m.from)}, {listTime(mode.m.receivedAt, new Date())}: {mode.m.preview}</p>
          {/if}
        {/if}
        <div class="rule"></div>
        <label for="reply-body" class="sr">Message</label>
        <!-- svelte-ignore a11y_autofocus -->
        <textarea id="reply-body" rows={mode.kind === "forward" ? 4 : 9} class="body focus" bind:value={text} autofocus={mode.kind !== "forward"}></textarea>
        <SignatureLine reply bind:sign />
        {#if mode.kind === "forward"}
          {@const f = mode.m}
          <div class="forwarded t-small" data-testid="forwarded">
            <span class="muted">---------- Forwarded message ----------</span>
            <span><span class="muted">From:</span> {(f.from ?? []).map((a) => a.name ? `${a.name} <${a.email}>` : a.email).join(", ")}</span>
            <span><span class="muted">Date:</span> {fullTime(f.receivedAt, new Date())}</span>
            <span><span class="muted">Subject:</span> {f.subject}</span>
            {#if f.to?.length}<span><span class="muted">To:</span> {f.to.map((a) => a.name || a.email).join(", ")}</span>{/if}
            <span class="fwd-text">{f.text}</span>
            {#if f.attachments?.length}
              <span class="files">{#each f.attachments as a, i (i)}<a href={api.fileHref(a)} download={a.name} class="file press focus" aria-label={`Download ${a.name}`}><Icon name="attach" />{a.name}</a>{/each}</span>
            {/if}
          </div>
        {/if}
        {#if sendError}
          <p class="t-small error" role="alert">Couldn't send. Try again in a moment.{#if sendError.requestId} Request id <span class="mono">{sendError.requestId}</span>{/if}</p>
        {/if}
        <div class="actions">
          <button type="submit" class="btn btn-primary btn-l press focus" disabled={sending || (mode.kind !== "forward" && !text.trim())}><Icon name="send" />{sending ? "Sending" : "Send"}</button>
          {#if mode.kind !== "forward"}<label class="keep t-small"><input type="checkbox" bind:checked={keep} class="focus" />Move to Keep after sending</label>{/if}
          <button type="button" class="btn btn-ghost btn-s press focus discard" onclick={discard}>Discard</button>
        </div>
      </form>
    {:else}
      <button type="button" class="prompt press focus" aria-keyshortcuts="r" onclick={() => compose("reply")} data-testid="reply-field">
        <Avatar person={session.user} size="m" self />
        <span class="ellipsis grow">Reply to {recipients}</span>
        <kbd class="kbd mono" aria-hidden="true">r</kbd>
      </button>
    {/if}
  {/if}
</div>


{#snippet messageMenu(m: Message)}
  {#if !trash}
    <details class="menu-anchor">
      <summary class="btn btn-ghost btn-s icon-btn press focus" aria-label={`Actions for the message from ${senderName(m.from)}`} data-testid="message-menu"><Icon name="more" class="icon-m" /></summary>
      <div class="menu card" role="menu" aria-label="Message actions">
        <button type="button" role="menuitem" class="menu-item row-hover focus" onclick={(e) => compose("one", m, e)}><Icon name="reply" />Reply</button>
        <button type="button" role="menuitem" class="menu-item row-hover focus" onclick={(e) => compose("forward", m, e)}><Icon name="forward" />Forward</button>
        <span class="menu-line" role="separator"></span>
        <button type="button" role="menuitem" class="menu-item row-hover focus" onclick={(e) => unreadOne(m, e)}><Icon name="unread" />Mark unread from here</button>
        <button type="button" role="menuitem" class="menu-item row-hover focus" onclick={(e) => deleteOne(m, e)}><Icon name="trash" />Delete this message</button>
      </div>
    </details>
  {/if}
{/snippet}

{#snippet article(m: Message)}
  <article class="message card">
    <div class="from">
      <Avatar person={senderName(m.from)} size="xl" />
      <span class="who">
        <span class="t-body-strong">{#if m.unread}<span class="dot" aria-hidden="true"></span><span class="sr">Unread. </span>{/if}{senderName(m.from)}</span>
        <span class="t-small muted ellipsis">{m.from?.[0]?.email ?? ""}{m.to?.length ? ` · to ${m.to.map((a) => a.name || a.email).join(", ")}` : ""}</span>
      </span>
      <span class="t-small muted">{fullTime(m.receivedAt, new Date())}</span>
      {@render messageMenu(m)}
    </div>
    <!-- The invitation card loads as a chunk of its own, only for a mail that carries an invitation. -->
    {#each (m.attachments ?? []).filter(isInvite).slice(0, 1) as ics (ics.blobId)}
      {#await import("../components/InviteCard.svelte") then c}<c.default file={ics} from={senderName(m.from)} />{:catch}
        <States title="The invitation did not load" text="Fluyo may have been updated since this tab opened, or the connection dropped. Try again to load the current version."
          art="unplugged" error={new ApiError(0, "The invitation did not load.", "")} onretry={() => location.reload()} />
      {/await}
    {/each}
    <!-- Times offered in the mail show as a card with Book buttons; it loads as a chunk of its own, only for such a mail, and never on the sender's own copy. -->
    {#each m.from?.some((a) => a.email.toLowerCase() === session.user.toLowerCase()) ? [] : offerLinks(m.text ?? "", location.origin).slice(0, 1) as o (o.link)}
      {#await import("../components/OfferCard.svelte") then c}
        <c.default link={o.link} from={senderName(m.from)} to={m.to} />
      {:catch}
        <!-- Without the card the times are still links in the text below. -->
      {/await}
    {/each}
    <MailArticle id={m.id} sender={m.from?.[0]?.email.toLowerCase() ?? ""} name={senderName(m.from)}>
      {#snippet fallback()}<div class="t-body-l text">{m.text}</div>{/snippet}
    </MailArticle>
    <!-- keyed by place: a blobId names the content, so the same file attached twice repeats it -->
    {#if m.attachments?.length}
      <div class="files">{#each m.attachments as f, i (i)}<span class="att"><a href={api.fileHref(f)} download={f.name} class="file t-small press focus" aria-label={`Download ${f.name}`}><Icon name="attach" />{f.name}</a>{#if office.test(f.name)}<button type="button" class="file t-small press focus" onclick={() => (attaching = { file: f, subject: m.subject ?? "" })} aria-label={`Open ${f.name}`} data-testid="attachment-open">Open</button>{/if}</span>{/each}</div>
    {/if}
  </article>
{/snippet}

{#if attaching}
  {#await import("../components/OpenAttachment.svelte") then m}<m.default file={attaching.file} subject={attaching.subject} onclose={() => (attaching = null)} />{/await}
{/if}

<style>
  .bar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-3); }
  .tools { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); margin-left: auto; }
  .pressed { background: var(--accent-tint); border-color: transparent; color: var(--accent-ink); }
  .anchor { position: relative; }
  .pop { position: absolute; left: 0; top: calc(100% + var(--space-2)); z-index: 4; }
  .icon-btn { width: var(--control-s); padding: 0; justify-content: center; }
  .bar-skeleton { width: 70%; height: var(--space-8); border-radius: var(--radius-pill); background: var(--divider); }
  .head { display: flex; flex-direction: column; gap: var(--space-2); }
  .subject { text-wrap: balance; }
  .meta { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .fold {
    align-self: center; min-height: var(--control-xs); padding: 0 var(--space-4); border: var(--hairline) solid var(--border-control);
    border-radius: var(--radius-pill); background: var(--surface); color: var(--ink-2); cursor: pointer;
  }
  .stack { display: flex; flex-direction: column; gap: var(--space-3); }
  .collapsed { display: flex; align-items: center; gap: var(--space-2); padding-right: var(--space-3); }
  .collapsed:has(details[open]) { position: relative; z-index: 3; }
  .expand {
    flex: 1 1 auto; min-width: 0; display: grid; grid-template-columns: var(--avatar-m) minmax(0, 1fr) auto; gap: var(--space-3); align-items: center;
    padding: var(--space-3) var(--space-2) var(--space-3) var(--space-5); border: var(--hairline) solid transparent; border-radius: var(--radius-card);
    background: transparent; color: var(--ink-2); text-align: left; cursor: pointer; font: inherit;
  }
  .dot { display: inline-block; margin-right: var(--space-2); vertical-align: middle; width: var(--dot); height: var(--dot); border-radius: 50%; background: var(--accent); }
  .quote { padding-left: var(--space-3); border-left: calc(var(--hairline) * 2) solid var(--divider); color: var(--ink-2); }
  .field { flex: 1 1 auto; min-width: 0; min-height: var(--control-m); padding: 0 var(--space-2); border: var(--hairline) solid transparent; border-radius: var(--radius-input); background: transparent; color: var(--ink); font: inherit; }
  .forwarded { display: flex; flex-direction: column; gap: var(--space-1); padding: var(--space-4); border-radius: var(--radius-input); background: var(--ground); color: var(--ink-2); }
  .fwd-text { margin-top: var(--space-2); max-height: calc(var(--control-l) * 4); overflow: hidden; white-space: pre-wrap; overflow-wrap: anywhere; }
  .name { font-weight: var(--ui-weight); color: var(--ink); }
  .message { padding: var(--space-7) var(--space-8) var(--space-8); display: flex; flex-direction: column; gap: var(--space-6); }
  .from { display: grid; grid-template-columns: var(--avatar-xl) minmax(0, 1fr) auto auto; gap: var(--space-3); align-items: center; }
  .message:has(details[open]) { position: relative; z-index: 3; }
  .who { display: flex; flex-direction: column; min-width: 0; }
  .text { max-width: var(--measure-body); white-space: pre-wrap; overflow-wrap: anywhere; }
  .files { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .att { display: inline-flex; gap: var(--space-1); }
  button.file { font: inherit; cursor: pointer; }
  .file { display: inline-flex; align-items: center; gap: var(--space-2); min-height: var(--control-s); padding: 0 var(--space-3); border-radius: var(--radius-pill); background: var(--surface-chip); color: var(--ink-2); border: var(--hairline) solid transparent; text-decoration: none; }
  @media (hover: hover) { .file:hover { border-color: var(--border-control); color: var(--ink); } }
  .prompt {
    display: flex; align-items: center; gap: var(--space-3); min-height: calc(var(--control-l) + var(--space-5)); padding: 0 var(--space-4);
    border-radius: var(--radius-card); border: var(--hairline) dashed var(--border-dashed); background: var(--surface);
    color: var(--muted); font: inherit; text-align: left; cursor: pointer;
  }
  .grow { flex: 1; min-width: 0; }
  .kbd {
    display: inline-flex; align-items: center; justify-content: center; min-width: var(--badge); height: var(--badge); padding: 0 var(--space-1);
    border: var(--hairline) solid var(--border-control); border-bottom-width: calc(var(--hairline) * 2); border-radius: var(--radius-input);
    background: var(--surface); color: var(--ink-2);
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
