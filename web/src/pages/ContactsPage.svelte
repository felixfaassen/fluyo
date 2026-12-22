<script lang="ts">
  import { tick } from "svelte";
  import Avatar from "../components/Avatar.svelte";
  import ContactDialog from "../components/ContactDialog.svelte";
  import Icon from "../components/Icon.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { api, type ApiError, type CalEvent, type Contact, type Summary } from "../lib/api";
  import { addDays, slotText } from "../lib/calendar";
  import { colleague, countLine, groupOf, groups, letterOf, lettered, rowLine } from "../lib/contacts";
  import { firstName, listTime } from "../lib/format";
  import { latest } from "../lib/search";
  import { cursor, go, handle, pageKeys, replace, route, session, startWith } from "../lib/state.svelte";

  // Contacts, row 4 of the Calendar canvas: everyone by name with the letter groups to jump to, a search on
  // names, companies and addresses, and one contact with their recent mail (a mail search on the
  // address) and the next event together. The address holds both (/contacts?q=&id=).
  const s = $derived.by(() => {
    const p = new URLSearchParams(route.search);
    return { q: p.get("q") ?? "", id: p.get("id") ?? "" };
  });
  const hrefOf = (q: string, id = "") => {
    const p = new URLSearchParams();
    if (q.trim()) p.set("q", q.trim());
    if (id) p.set("id", id);
    return `/contacts${p.size ? `?${p}` : ""}`;
  };

  let text = $state("");
  let input: HTMLInputElement;
  $effect(() => {
    if (document.activeElement !== input) text = s.q;
  });
  let timer: ReturnType<typeof setTimeout> | undefined;
  function typing() {
    clearTimeout(timer);
    timer = setTimeout(() => replace(hrefOf(text)), 250);
  }
  $effect(() => () => clearTimeout(timer));
  function keydown(e: KeyboardEvent) {
    if (e.key === "ArrowDown" || e.key === "Enter") {
      e.preventDefault();
      clearTimeout(timer);
      replace(hrefOf(text, s.id));
      document.querySelector<HTMLElement>("main [data-row]")?.focus();
    } else if (e.key === "Escape") {
      e.preventDefault();
      if (text) {
        text = "";
        replace(hrefOf(""));
      } else input.blur();
    }
  }

  let items = $state<Contact[]>([]);
  let loading = $state(true);
  let error = $state<ApiError | null>(null);
  let version = $state(0);
  const run = latest<Contact[]>();
  $effect(() => () => run.cancel());
  $effect(() => {
    const q = s.q;
    void version;
    loading = true;
    run((signal) => api.contacts(q, signal)).then(
      (cs) => {
        if (cs) [items, error, loading] = [cs, null, false];
      },
      (err) => ([error, loading] = [handle(err), false]),
    );
  });

  const rows = $derived(s.q ? items.map((contact) => ({ contact, letter: "" })) : lettered(items));
  const current = $derived(items.find((c) => c.id === s.id) ?? rows[0]?.contact);
  const user = $derived(session.user);
  const href = (c: Contact) => hrefOf(s.q, c.id);
  function open(e: MouseEvent, c: Contact) {
    if (e.metaKey || e.ctrlKey || e.shiftKey) return;
    e.preventDefault();
    replace(href(c));
  }

  // The letter switcher: the group of the open contact is marked; a group jumps to its first letter.
  const group = $derived(current ? groupOf(letterOf(current.name)) : 0);
  async function jump(i: number) {
    const first = rows.find((r) => groups[i].letters.includes(letterOf(r.contact.name))) ?? rows.find((r) => groupOf(letterOf(r.contact.name)) > i);
    if (!first) return;
    replace(href(first.contact));
    await tick();
    const row = document.querySelector<HTMLElement>(`main [data-row="${CSS.escape(first.contact.id)}"]`);
    row?.scrollIntoView({ block: "nearest" });
    row?.focus();
  }

  // The open contact's recent mail, and the next event with them in it.
  let mail = $state<Summary[]>([]);
  let mailLoading = $state(false);
  $effect(() => {
    const addr = current?.emails?.[0];
    mail = [];
    if (!addr) return;
    const ctrl = new AbortController();
    mailLoading = true;
    api.search({ q: addr }, 4, ctrl.signal).then(
      (m) => ([mail, mailLoading] = [m.slice(0, 4), false]),
      (err) => {
        if (!ctrl.signal.aborted) [mailLoading] = [false, handle(err)];
      },
    );
    return () => ctrl.abort();
  });
  let coming = $state<CalEvent[]>([]);
  $effect(() => {
    const now = new Date();
    api.events(now, addDays(now, 56)).then((es) => (coming = es), handle);
  });
  const together = $derived(
    current ? coming.find((e) => e.attendees?.some((a) => (current.emails ?? []).some((m) => m.toLowerCase() === a.email.toLowerCase()))) : undefined,
  );

  let dialog = $state<{ contact: Contact | null } | null>(null);
  function saved(c: Contact) {
    dialog = null;
    version++;
    replace(hrefOf("", c.id));
  }
  function write(c: Contact) {
    startWith.to = (c.emails ?? []).slice(0, 1).map((email) => ({ name: c.name, email }));
    go("/compose");
  }
  const who = (m: Summary) => (m.from?.[0]?.email?.toLowerCase() === user.toLowerCase() ? "You" : firstName((m.from?.[0]?.name || m.from?.[0]?.email || "").split(/[\s@]/)[0]));

  $effect(() => {
    pageKeys.keys = { n: () => (dialog = { contact: null }), e: () => current && (dialog = { contact: current }) };
    return () => (pageKeys.keys = null);
  });
</script>

<div class="wide">
  <header class="header">
    <div class="titles">
      <h1 class="t-display-xl page-title">Contacts</h1>
      <p class="muted">Everyone you mail with, and your colleagues, with their addresses and numbers.</p>
    </div>
    <button type="button" class="btn btn-l press focus" aria-keyshortcuts="n" onclick={() => (dialog = { contact: null })}><Icon name="plus" />New contact</button>
  </header>

  <div class="split">
    <section aria-label="People" class="people">
      <form role="search" class="field focus-within" onsubmit={(e) => e.preventDefault()}>
        <Icon name="search" />
        <input bind:this={input} bind:value={text} oninput={typing} onkeydown={keydown} type="search" id="search-q" aria-label="Search contacts"
          placeholder="Search names, companies, addresses" autocomplete="off" aria-keyshortcuts="/" />
        {#if text}<button type="button" class="clear press focus" aria-label="Clear the search" onclick={() => { text = ""; replace(hrefOf("")); input.focus(); }}><Icon name="close" /></button>{/if}
      </form>
      {#if !s.q}
        <nav aria-label="Jump to a letter" class="letters">
          {#each groups as g, i (g.label)}
            <button type="button" class="letter press focus" class:on={group === i && !!current} aria-current={group === i && !!current ? "true" : undefined} onclick={() => jump(i)}>{g.label}</button>
          {/each}
        </nav>
      {/if}
      {#if !loading || items.length}
        <span class="t-small muted count" aria-live="polite">{s.q ? `${items.length === 1 ? "1 person" : `${items.length} people`} for “${s.q}”` : countLine(items, user)}</span>
      {/if}
      {#if error && !items.length}
        <States title="Contacts did not load" text="Fluyo could not reach your address book. Try again in a moment." {error} onretry={() => version++} />
      {:else if loading && !items.length}
        <Skeleton label="Loading contacts" />
      {:else if !items.length}
        <States title={s.q ? `No one matches “${s.q}”` : "No contacts yet"} text={s.q ? "Search looks at names, companies and addresses." : "Add the people you mail with, with their numbers and company."}
          action={s.q ? "Clear the search" : undefined} href={s.q ? hrefOf("") : undefined} />
      {:else}
        <div class="card list">
          {#each rows as r (r.contact.id)}
            {#if r.letter}<span class="t-small heading" aria-hidden="true">{r.letter}</span>{/if}
            <a href={href(r.contact)} onclick={(e) => open(e, r.contact)} class="row press focus" class:on={current?.id === r.contact.id} class:row-sel={cursor.id === r.contact.id}
              aria-current={current?.id === r.contact.id ? "page" : undefined} data-row={r.contact.id} data-label={r.contact.name} data-testid="contact-row">
              <Avatar person={r.contact.name} size="m" />
              <span class="text"><span class="t-ui strong">{r.contact.name}</span><span class="t-small muted ellipsis">{rowLine(r.contact)}</span></span>
              {#if colleague(r.contact, user)}<span class="tag t-caption">Colleague</span>{/if}
            </a>
          {/each}
        </div>
      {/if}
    </section>

    {#if current}
      <section aria-labelledby="ct-name" class="card contact" data-testid="contact">
        <div class="top">
          <span class="big"><Avatar person={current.name} size="xl" /></span>
          <div class="who"><h2 id="ct-name" class="t-display-s">{current.name}</h2>{#if current.organization}<span class="ink-2">{current.organization}</span>{/if}</div>
          <div class="acts">
            {#if current.emails?.length}<button type="button" class="btn btn-primary btn-l press focus" onclick={() => write(current)}><Icon name="write" />Write</button>{/if}
            {#if colleague(current, user)}
              <a class="btn btn-l press focus" href={`/calendar/plan?with=${encodeURIComponent(current.emails?.[0] ?? "")}`}
                onclick={(e) => { e.preventDefault(); go(`/calendar/plan?with=${encodeURIComponent(current.emails?.[0] ?? "")}`); }}><Icon name="calendar" />Plan a meeting</a>
            {/if}
            <button type="button" class="btn btn-l press focus" aria-keyshortcuts="e" onclick={() => (dialog = { contact: current })}>Edit</button>
          </div>
        </div>
        <dl class="facts">
          <div><dt class="t-caption muted"><Icon name="mail" />Email</dt><dd>{#each current.emails ?? [] as m (m)}<span>{m}</span>{:else}<span class="muted">None yet</span>{/each}</dd></div>
          <div><dt class="t-caption muted"><Icon name="phone" />Phone</dt><dd>{#each current.phones ?? [] as p (p)}<a href={`tel:${p.replace(/\s/g, "")}`}>{p}</a>{:else}<span class="muted">None yet</span>{/each}</dd></div>
          {#if together}<div><dt class="t-caption muted"><Icon name="calendar" />Next together</dt><dd>{together.title || "Busy"}, {slotText(together)}</dd></div>{/if}
        </dl>
        {#if current.emails?.length}
          <section aria-labelledby="ct-mail" class="recent">
            <div class="recent-head"><h3 id="ct-mail" class="t-ui strong">Recent mail</h3>
              <a class="t-small" href={`/search?q=${encodeURIComponent(current.emails[0])}`} onclick={(e) => { e.preventDefault(); go(`/search?q=${encodeURIComponent(current.emails?.[0] ?? "")}`); }}>All mail with {firstName(current.name.split(" ")[0])}</a></div>
            {#if mailLoading && !mail.length}<p class="t-small muted">Looking through your mail…</p>
            {:else if !mail.length}<p class="t-small muted">No mail with {current.name} yet.</p>
            {:else}
              {#each mail as m (m.id)}
                <a class="mail press focus" href={`/message/${encodeURIComponent(m.id)}`} onclick={(e) => { e.preventDefault(); go(`/message/${encodeURIComponent(m.id)}`); }} data-testid="recent-mail">
                  <span class="t-small muted">{who(m)}</span>
                  <span class="text"><span class="t-ui strong ellipsis">{m.subject || "(no subject)"}</span><span class="t-small muted ellipsis">{m.preview}</span></span>
                  <span class="t-small muted">{listTime(m.receivedAt, new Date())}</span>
                </a>
              {/each}
            {/if}
          </section>
        {/if}
        {#if colleague(current, user)}<p class="t-small muted">A colleague: their calendar can go beside yours under Calendar when they share it.</p>{/if}
      </section>
    {/if}
  </div>
</div>

{#if dialog}<ContactDialog contact={dialog.contact} onclose={() => (dialog = null)} onsaved={saved} />{/if}

<style>
  .wide { max-width: var(--decide-max); margin: 0 auto; display: flex; flex-direction: column; gap: var(--space-8); }
  .header { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: var(--space-4) var(--space-6); }
  .titles { display: flex; flex-direction: column; gap: var(--space-1); flex: 1 1 var(--header-text-basis); min-width: 0; }
  .split { display: flex; flex-wrap: wrap; gap: var(--space-6); align-items: flex-start; }
  .people { flex: 0 1 var(--decide-col-min); min-width: var(--pile-min); display: flex; flex-direction: column; gap: var(--space-3); }
  .field {
    display: flex; align-items: center; gap: var(--space-2); min-height: var(--control-l); padding: 0 var(--space-3) 0 var(--space-4);
    border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); background: var(--surface); color: var(--muted);
  }
  .field input { flex: 1 1 auto; min-width: 0; min-height: var(--control-m); border: 0; background: transparent; color: var(--ink); font: inherit; outline: none; }
  .field input::-webkit-search-cancel-button { display: none; }
  .clear { display: flex; align-items: center; justify-content: center; width: var(--control-s); height: var(--control-s); padding: 0; border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: var(--ink-2); cursor: pointer; }
  .letters { display: flex; gap: var(--space-1); }
  .letter {
    flex: 1 1 0; min-height: var(--control-l); border: var(--hairline) solid var(--border-control); border-radius: var(--radius-row);
    background: transparent; color: var(--ink); font-size: var(--small-size); font-weight: var(--ui-weight); font-variant-numeric: tabular-nums; cursor: pointer;
  }
  .letter.on { background: var(--accent); border-color: var(--accent); color: var(--on-accent); }
  .count { padding: 0 var(--space-2); }
  .list { display: flex; flex-direction: column; padding: var(--space-2); }
  .heading { padding: var(--space-2) var(--space-3) var(--space-1); color: var(--label); font-weight: var(--body-strong-weight); }
  .row {
    display: flex; align-items: center; gap: var(--space-3); min-height: calc(var(--control-l) + var(--space-3)); padding: var(--space-1) var(--space-3);
    border: var(--hairline) solid transparent; border-radius: var(--radius-row); color: var(--ink); text-decoration: none;
  }
  .row:hover { background: var(--surface-focus); }
  .row.on { background: var(--accent-tint); }
  .text { display: flex; flex-direction: column; min-width: 0; flex: 1; }
  .strong { font-weight: var(--body-strong-weight); }
  .tag { flex: none; padding: var(--hairline) var(--space-2); border-radius: var(--radius-pill); background: var(--surface-chip); color: var(--ink-2); font-weight: var(--ui-weight); }
  .contact { flex: 1 1 var(--page-basis); min-width: 0; display: flex; flex-direction: column; gap: var(--space-6); padding: var(--space-6) var(--space-7); }
  .top { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-4) var(--space-5); }
  .big :global(.avatar) { width: calc(var(--avatar-xl) * 1.5); height: calc(var(--avatar-xl) * 1.5); font-size: var(--display-s-size); }
  .who { display: flex; flex-direction: column; gap: var(--hairline); flex: 1 1 var(--step-basis); min-width: 0; }
  .ink-2 { color: var(--ink-2); }
  .acts { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .facts {
    margin: 0; display: grid; grid-template-columns: repeat(auto-fit, minmax(min(var(--step-basis), 100%), 1fr)); gap: var(--space-4) var(--space-6);
    padding: var(--space-4) 0; border-top: var(--hairline) solid var(--divider); border-bottom: var(--hairline) solid var(--divider);
  }
  .facts dt { display: flex; align-items: center; gap: var(--space-2); }
  .facts dd { margin: 0; display: flex; flex-direction: column; overflow-wrap: anywhere; }
  .facts dd a { color: var(--ink); text-decoration: none; }
  .recent { display: flex; flex-direction: column; gap: var(--space-2); }
  .recent-head { display: flex; align-items: baseline; justify-content: space-between; gap: var(--space-3); }
  .mail {
    display: grid; grid-template-columns: var(--space-14) minmax(0, 1fr) auto; gap: var(--hairline) var(--space-3); align-items: baseline;
    padding: var(--space-3); border: var(--hairline) solid transparent; border-bottom-color: var(--divider); border-radius: var(--radius-row); color: var(--ink); text-decoration: none;
  }
  .mail:hover { background: var(--surface-focus); }
</style>
