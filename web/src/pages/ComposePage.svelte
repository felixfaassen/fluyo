<script lang="ts">
  import { onDestroy, untrack } from "svelte";
  import AddressField from "../components/AddressField.svelte";
  import ConfirmDialog from "../components/ConfirmDialog.svelte";
  import Icon from "../components/Icon.svelte";
  import SignatureLine from "../components/SignatureLine.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { api, type Address, type ApiError, type Attachment, type Draft, type OfferMade } from "../lib/api";
  import { savedText, sizeText } from "../lib/compose";
  import { around, joined, offerLinks } from "../lib/offer";
  import { andList, shortName } from "../lib/format";
  import { announce, drafts, go, handle, replace, searchBack, startWith } from "../lib/state.svelte";

  // New message, row 5 of the Mail canvas: To, Cc and Bcc as chips with the people mailed with, a subject,
  // the text and files. Fluyo saves it in Drafts at each pause in typing, as a new version in place of the
  // last, so every mail app sees it; id opens a saved draft again. Sending takes it out of Drafts.
  // Offer times (Calendar canvas row 7, ⌘⇧O) opens your week beside the message; the times drawn there go in the text as
  // a block with one link per time, shown here as a card between the text before and after it.
  let { id = "" }: { id?: string } = $props();

  type Item = { key: number; name: string; size: number; type: string; blobId: string; state: "up" | "done" | "large"; ctrl?: AbortController };

  const back = untrack(() => ({ ...searchBack })); // the page Write was pressed on
  const start = { to: startWith.to, subject: startWith.subject }; // Write on a contact or an event
  Object.assign(startWith, { to: [], subject: "" });
  let to = $state<Address[]>(start.to);
  let cc = $state<Address[]>([]);
  let bcc = $state<Address[]>([]);
  let bad = $state<Record<"to" | "cc" | "bcc", string[]>>({ to: [], cc: [], bcc: [] });
  let typed = $state<Record<"to" | "cc" | "bcc", string>>({ to: "", cc: "", bcc: "" });
  let subject = $state(start.subject);
  let text = $state("");
  let offer = $state<OfferMade | null>(null); // the offer of times in the message, between text and after
  let after = $state("");
  let drawing = $state(false);
  let cursorAt = -1; // where the block goes in the text: the caret when Offer times opened
  let files = $state<Item[]>([]);
  let ccShown = $state(false);
  let people = $state<Address[]>([]);
  let maxUpload = $state(0);
  let draftId = $state("");
  let savedAt = $state<Date | null>(null);
  let saveFailed = $state(false);
  let loading = $state(false);
  let loadError = $state<ApiError | null>(null);
  let sending = $state(false);
  let failed = $state(false);
  let problem = $state<{ title: string; text: string } | null>(null);
  let asking = $state<"discard" | "leave" | null>(null);
  let dragging = $state(false);
  let picker = $state<HTMLInputElement>();
  let fields = $state<Record<"to" | "cc" | "bcc", AddressField | undefined>>({ to: undefined, cc: undefined, bcc: undefined });
  let done = false; // sent or discarded: nothing more to save
  let nextKey = 0;

  const limitMB = $derived(Math.floor((maxUpload || 50_000_000) / 1_000_000));
  const attachments = $derived(files.filter((f) => f.state === "done").map(({ blobId, name, type, size }): Attachment => ({ blobId, name, type, size })));
  // The signature choice for this message only; undefined follows the person's setting. The draft keeps it.
  let sign = $state<boolean | undefined>();
  const body = $derived(offer ? joined(text, offer.text, after) : text);
  const content = $derived<Draft>({ to, cc, bcc, subject, text: body, attachments, signature: sign });
  const written = $derived(!!(to.length || cc.length || bcc.length || subject.trim() || body.trim() || files.length));
  const large = $derived(files.find((f) => f.state === "large"));
  const shown = $derived(
    problem ??
      (large ? { title: "Too large to attach.", text: `${large.name} is ${sizeText(large.size)}; attachments can be ${limitMB} MB in all. Share a link to it instead, or remove it.` } : null),
  );

  $effect(() => {
    api.composeInfo().then(
      (i) => {
        people = i.people ?? [];
        maxUpload = i.maxUpload;
      },
      handle, // no suggestions then; typing an address still works
    );
  });

  // A draft from Drafts opens whole; the address bar follows the saved version, so it is not loaded again.
  $effect(() => {
    const want = id;
    untrack(() => {
      if (want && want !== draftId) void open(want);
    });
  });
  async function open(want: string) {
    loading = true;
    loadError = null;
    try {
      const d = await api.draft(want);
      [to, cc, bcc, subject, text, sign] = [d.to ?? [], d.cc ?? [], d.bcc ?? [], d.subject, d.text, d.signature];
      [offer, after] = [null, ""];
      await takeOffer(d.text);
      files = (d.attachments ?? []).map((a) => ({ ...a, key: nextKey++, state: "done" as const }));
      ccShown = !!(cc.length || bcc.length);
      [draftId, savedAt] = [d.id, new Date(d.savedAt)];
      savedKey = JSON.stringify(content);
    } catch (err) {
      loadError = handle(err);
    } finally {
      loading = false;
    }
  }

  // A draft that holds an offer of times as written shows it as the card again.
  async function takeOffer(full: string) {
    const found = offerLinks(full, location.origin)[0];
    if (!found) return;
    try {
      const m = await api.offer(found.link);
      const a = around(full, m.text);
      if (a) [text, offer, after] = [a.before, m, a.after];
    } catch {
      // Someone else's offer, or one that ended: the links stay in the text as written.
    }
  }

  function openOffer() {
    if (drawing) return;
    const ta = document.getElementById("new-body") as HTMLTextAreaElement | null;
    cursorAt = ta && document.activeElement === ta ? ta.selectionStart : -1;
    drawing = true;
  }
  function inserted(m: OfferMade) {
    if (!offer) {
      const at = cursorAt < 0 ? text.length : cursorAt;
      [text, after] = [text.slice(0, at), text.slice(at)];
    }
    offer = m;
    drawing = false;
    announce(`${m.options.length} time${m.options.length > 1 ? "s" : ""} inserted. Each is a link that books it.`);
  }

  // Saving: at each pause of a moment and a half, one save at a time, each in place of the one before.
  let savedKey = JSON.stringify({ to: [], cc: [], bcc: [], subject: "", text: "", attachments: [] });
  let timer: ReturnType<typeof setTimeout> | undefined;
  let saving: Promise<void> | null = null;
  $effect(() => {
    const key = JSON.stringify(content);
    untrack(() => {
      if (key === savedKey || loading || done) return;
      if (problem && !failed) problem = null; // what the person changes answers the problem shown
      clearTimeout(timer);
      timer = setTimeout(save, 1500);
    });
  });
  async function save() {
    clearTimeout(timer);
    while (saving) await saving;
    const key = JSON.stringify(content);
    if (done || key === savedKey || !written) return;
    const d = { ...content, draft: draftId || undefined };
    let gone = false;
    saving = (async () => {
      try {
        const old = draftId;
        draftId = await api.saveDraft(d);
        [savedKey, savedAt, saveFailed] = [key, new Date(), false];
        const summary = { id: draftId, savedAt: savedAt.toISOString(), to: d.to ?? [], subject: d.subject ?? "", preview: (d.text ?? "").slice(0, 256) };
        drafts.items = [summary, ...drafts.items.filter((x) => x.id !== old && x.id !== draftId)];
        if (alive && !done && id !== draftId) replace(`/compose/${encodeURIComponent(draftId)}`);
      } catch (err) {
        const e = handle(err);
        // The saved version went away: deleted in another mail app, or replaced from another tab.
        // Let go of its id, so this save starts a new draft.
        gone = e.status === 404 && !!d.draft;
        if (gone) {
          drafts.items = drafts.items.filter((x) => x.id !== d.draft);
          draftId = "";
        } else saveFailed = true; // the next pause tries again
      } finally {
        saving = null;
      }
    })();
    await saving;
    if (gone) await save();
  }
  // Leaving the page keeps what was written since the last save.
  let alive = true;
  onDestroy(() => {
    alive = false;
    if (!done && JSON.stringify(content) !== savedKey) void save();
  });

  function commitAll() {
    for (const f of Object.values(fields)) f?.commit();
  }

  async function send() {
    if (sending) return;
    commitAll();
    const wrong = [...bad.to, ...bad.cc, ...bad.bcc][0];
    if (wrong) return void (problem = { title: "Not sent yet.", text: `“${wrong}” is not a mail address. Correct it or remove it, then send.` });
    if (!to.length) {
      problem = { title: "Not sent yet.", text: "Add who it goes to in To." };
      return document.getElementById("new-to")?.focus();
    }
    if (large) return;
    if (files.some((f) => f.state === "up")) return void (problem = { title: "Not sent yet.", text: "A file is still attaching. Send once it shows its size." });
    sending = true;
    problem = null;
    clearTimeout(timer);
    while (saving) await saving;
    const attempt = () => api.send({ ...content, draft: draftId || undefined });
    try {
      try {
        await attempt();
      } catch (err) {
        const e = handle(err);
        if (e.status !== 404 || !draftId) throw e;
        // The saved draft went away since the last save: keep the message in a new one, and send that.
        drafts.items = drafts.items.filter((x) => x.id !== draftId);
        [draftId, savedKey] = ["", ""];
        await save();
        await attempt();
      }
      done = true;
      drafts.items = drafts.items.filter((x) => x.id !== draftId);
      announce(`Sent to ${andList(to.map(shortName))}.`);
      go(back.href);
    } catch (err) {
      const e = handle(err);
      failed = true;
      await save(); // so Drafts holds what failed to send
      const kept = !!draftId && !saveFailed && savedKey === JSON.stringify(content);
      problem = {
        title: "Not sent.",
        text:
          e.status === 400 || e.status === 422 ? e.message
          : kept ? "The mail server did not answer. Your message is kept in Drafts, nothing is lost. Try again in a moment."
          : "The mail server did not answer, and Fluyo could not keep your message in Drafts. It is still here; try again in a moment.",
      };
    } finally {
      sending = false;
    }
  }

  function addFiles(list: FileList | null | undefined) {
    for (const f of list ?? []) {
      const total = files.filter((x) => x.state !== "large").reduce((n, x) => n + x.size, 0) + f.size;
      const item: Item = { key: nextKey++, name: f.name, size: f.size, type: f.type, blobId: "", state: total > (maxUpload || 50_000_000) ? "large" : "up" };
      files.push(item);
      if (item.state === "up") void upload(files[files.length - 1], f);
    }
  }
  async function upload(item: Item, f: File) {
    item.ctrl = new AbortController();
    try {
      const a = await api.upload(f, item.ctrl.signal);
      Object.assign(item, { blobId: a.blobId, type: a.type, size: a.size, state: "done" });
    } catch (err) {
      if (item.ctrl.signal.aborted) return;
      const e = handle(err);
      if (e.status === 413) item.state = "large";
      else {
        files = files.filter((x) => x.key !== item.key);
        problem = { title: "Not attached.", text: `Fluyo could not attach ${f.name}. Try again in a moment.` };
      }
    }
  }
  function removeFile(item: Item) {
    item.ctrl?.abort();
    files = files.filter((x) => x.key !== item.key);
  }
  function drop(e: DragEvent) {
    e.preventDefault();
    dragging = false;
    addFiles(e.dataTransfer?.files);
  }
  const hasFiles = (e: DragEvent) => !!e.dataTransfer?.types.includes("Files");

  function leave() {
    done = true;
    go(back.href);
  }
  async function discard() {
    done = true;
    clearTimeout(timer);
    while (saving) await saving;
    if (draftId) {
      try {
        await api.deleteDraft(draftId);
      } catch (err) {
        const e = handle(err);
        if (e.status !== 404) {
          done = false;
          asking = null;
          return announce("Fluyo could not discard the draft; it is still in Drafts. Try again in a moment.");
        }
      }
      drafts.items = drafts.items.filter((x) => x.id !== draftId);
    }
    announce("Draft discarded.");
    go(back.href);
  }
  async function keepAndLeave() {
    await save();
    leave();
  }

  function key(e: KeyboardEvent) {
    if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
      e.preventDefault();
      void send();
    }
  }
  // esc leaves; with something written it asks first. An open dialog or list answers esc itself, and
  // so does Offer times: esc closes it. ⌘⇧O (Ctrl+Shift+O) opens Offer times.
  function escape(e: KeyboardEvent) {
    if (e.key.toLowerCase() === "o" && e.shiftKey && (e.metaKey || e.ctrlKey) && !e.altKey && !asking && !loading) {
      e.preventDefault();
      return openOffer();
    }
    if (e.key !== "Escape" || asking || document.querySelector("[aria-modal=true]")) return;
    e.preventDefault();
    if (drawing) return void (drawing = false);
    if (written) asking = "leave";
    else leave();
  }
  const subjectName = $derived(subject.trim() ? `“${subject.trim()}”` : "This draft");
</script>

<svelte:window onkeydown={escape} />

<div class="column column-thread" class:drawing>
  <a href={back.href} onclick={(e) => { e.preventDefault(); void keepAndLeave(); }} class="back focus"><Icon name="back" />{back.label}</a>
  <header class="head">
    <h1 class="t-display-xl page-title">New message</h1>
    <p class="muted">Fluyo saves your draft as you write.</p>
  </header>

  {#if loadError}
    <States title="The draft did not open" text="Fluyo could not reach the mail server. Your draft is safe in Drafts. Try again in a moment." error={loadError} onretry={() => open(id)} action="Back to Drafts" href="/drafts" />
  {:else if loading}
    <Skeleton label="Opening the draft" />
  {:else}
    <div class="beside">
    <!-- svelte-ignore a11y_no_noninteractive_element_interactions (ctrl+↵ from any field, and files dropped anywhere on it) -->
    <form
      class="composer card focus-within" class:dragging aria-label="New message" data-testid="new-message"
      onsubmit={(e) => { e.preventDefault(); void send(); }} onkeydown={key}
      ondragover={(e) => { if (hasFiles(e)) { e.preventDefault(); dragging = true; } }}
      ondragleave={(e) => { if (e.currentTarget === e.target) dragging = false; }}
      ondrop={drop}
    >
      <AddressField id="new-to" label="To" bind:this={fields.to} bind:list={to} bind:bad={bad.to} bind:typed={typed.to} {people} taken={[...to, ...cc, ...bcc]} placeholder="Name or address">
        {#snippet end()}
          {#if !ccShown}<button type="button" class="btn btn-ghost btn-s press focus" onclick={() => (ccShown = true)}>Cc and Bcc</button>{/if}
        {/snippet}
      </AddressField>
      {#if ccShown}
        <div class="rule"></div>
        <AddressField id="new-cc" label="Cc" bind:this={fields.cc} bind:list={cc} bind:bad={bad.cc} bind:typed={typed.cc} {people} taken={[...to, ...cc, ...bcc]} />
        <div class="rule"></div>
        <AddressField id="new-bcc" label="Bcc" bind:this={fields.bcc} bind:list={bcc} bind:bad={bad.bcc} bind:typed={typed.bcc} {people} taken={[...to, ...cc, ...bcc]}>
          {#snippet end()}<span class="t-small hint">Bcc addresses get the message without the others seeing them.</span>{/snippet}
        </AddressField>
      {/if}
      <div class="rule"></div>
      <label for="new-subject" class="sr">Subject</label>
      <input id="new-subject" type="text" class="subject t-display-m focus" placeholder="Subject" bind:value={subject} data-testid="subject" />
      <div class="rule"></div>
      <label for="new-body" class="sr">Message</label>
      <textarea id="new-body" rows={offer ? 4 : 12} class="body focus" bind:value={text} data-testid="body"></textarea>
      {#if offer}
        {#await import("../components/OfferBlock.svelte") then m}
          <m.default bind:offer bind:text bind:after onchange={() => (drawing = true)} />
        {:catch}
          <p class="t-small muted">{offer.text}</p>
        {/await}
      {/if}

      {#if files.length}
        <ul aria-label="Attachments" class="files">
          {#each files as f (f.key)}
            <li class="file t-small" class:large={f.state === "large"} data-testid="attachment">
              <Icon name="attach" /><span class="file-name">{f.name}</span>
              <span>{f.state === "up" ? "Attaching" : f.state === "large" ? `${sizeText(f.size)}, not attached` : sizeText(f.size)}</span>
              <button type="button" class="remove press focus" aria-label={`Remove ${f.name}`} onclick={() => removeFile(f)}><Icon name="close" /></button>
            </li>
          {/each}
        </ul>
      {/if}

      <SignatureLine bind:sign />

      {#if shown}
        <p role="alert" class="problem t-ui" data-testid="compose-problem"><Icon name="alert" class="icon-m" /><span><strong>{shown.title}</strong> {shown.text}</span></p>
      {/if}

      <div class="actions">
        <button type="submit" class="btn btn-primary btn-l press focus" disabled={sending} aria-keyshortcuts="Control+Enter Meta+Enter"><Icon name="send" />{sending ? "Sending" : failed ? "Try again" : "Send"}</button>
        <button type="button" class="btn btn-ghost btn-l press focus icon-btn" aria-label="Attach a file" onclick={() => picker?.click()}><Icon name="attach" class="icon-m" /></button>
        <button type="button" class="btn btn-ghost btn-l press focus" class:on={drawing} aria-pressed={drawing} aria-keyshortcuts="Meta+Shift+O Control+Shift+O" aria-label="Offer times" onclick={openOffer} data-testid="offer-times">
          <Icon name="calendar" class="icon-m" /><span class="desktop-only" aria-hidden="true">Offer times</span><kbd class="desktop-only t-caption muted" aria-hidden="true">⌘⇧O</kbd>
        </button>
        <input type="file" multiple hidden bind:this={picker} onchange={(e) => { addFiles(e.currentTarget.files); e.currentTarget.value = ""; }} data-testid="file-picker" />
        <span class="t-small muted">Up to {limitMB} MB</span>
        <span class="end t-small muted">
          <span data-testid="saved">{saveFailed ? "Draft not saved yet" : savedAt ? savedText(savedAt) : ""}</span>
          <button type="button" class="btn btn-ghost btn-s press focus" onclick={() => (written ? (asking = "discard") : leave())}>Discard</button>
        </span>
      </div>
    </form>
    {#if drawing}
      <!-- Offer times loads as a chunk of its own, the first time it opens. -->
      {#await import("../components/OfferPanel.svelte") then m}
        <m.default {to} {subject} starts={offer?.options.map((o) => new Date(o)) ?? []} length={offer?.minutes ?? 30} oninsert={inserted} onclose={() => (drawing = false)} />
      {:catch}
        <p class="t-small" role="alert">Offer times did not load. Fluyo may have been updated since this tab opened: <a href={location.href}>reload the page</a> to try again.</p>
      {/await}
    {/if}
    </div>
  {/if}
</div>

{#if asking === "discard"}
  <ConfirmDialog
    title="Discard this draft?"
    text={`${subjectName} is deleted from Drafts, here and in your other mail apps.`}
    confirm="Discard"
    cancel="Keep writing"
    onconfirm={discard}
    oncancel={() => (asking = null)}
  />
{:else if asking === "leave"}
  <ConfirmDialog
    title="Leave this message?"
    text="It stays in Drafts as you wrote it, here and in your other mail apps. Open it there to write on."
    confirm="Leave"
    icon="back"
    cancel="Keep writing"
    onconfirm={keepAndLeave}
    oncancel={() => (asking = null)}
  />
{/if}

<style>
  .head { display: flex; flex-direction: column; gap: var(--space-1); }
  .on { background: var(--accent-tint); color: var(--accent-ink); }
  kbd { font-family: inherit; letter-spacing: var(--space-1); }
  .composer { padding: var(--space-6) var(--space-7); display: flex; flex-direction: column; gap: var(--space-4); }
  .composer.dragging { border-color: var(--accent); background: var(--surface-focus); }
  .rule { height: var(--hairline); background: var(--divider); }
  .hint { flex: 1 1 100%; }
  .subject {
    min-height: var(--control-m); padding: 0 var(--space-2); border: var(--hairline) solid transparent; border-radius: var(--radius-input);
    background: transparent; color: var(--ink);
  }
  .body {
    width: 100%; padding: var(--space-2); resize: vertical; border: var(--hairline) solid transparent; border-radius: var(--radius-input);
    font-family: inherit; font-size: var(--body-l-size); line-height: var(--body-l-line); color: var(--ink); background: transparent;
  }
  .files { margin: 0; padding: 0 var(--space-2); list-style: none; display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .file {
    display: inline-flex; align-items: center; gap: var(--space-2); min-height: var(--control-s); padding: 0 var(--space-1) 0 var(--space-3);
    border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: var(--surface-chip); color: var(--ink-2);
  }
  .file.large { border: var(--hairline) dashed var(--status-error-border); background: var(--status-error-bg); color: var(--status-error-fg); }
  .file-name { font-weight: var(--ui-weight); }
  .remove {
    width: var(--avatar-s); height: var(--avatar-s); padding: 0; display: flex; align-items: center; justify-content: center;
    border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: inherit; cursor: pointer;
  }
  .problem {
    margin: 0; display: flex; align-items: flex-start; gap: var(--space-3); padding: var(--space-3) var(--space-4);
    border-radius: var(--radius-input); background: var(--status-error-bg); color: var(--status-error-fg);
  }
  .problem :global(svg) { flex: none; margin-top: var(--space-1); }
  .actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
  .icon-btn { width: var(--control-l); padding: 0; justify-content: center; }
  .end { margin-left: auto; display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-1) var(--space-3); }
</style>
