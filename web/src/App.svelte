<script lang="ts">
  import { flushSync, untrack } from "svelte";
  import AppearanceMenu from "./components/AppearanceMenu.svelte";
  import Avatar from "./components/Avatar.svelte";
  import Icon from "./components/Icon.svelte";
  import SelectionBar from "./components/SelectionBar.svelte";
  import Sidebar from "./components/Sidebar.svelte";
  import { api, ApiError, type Action, type Decision, type Stream, type Summary } from "./lib/api";
  import States from "./components/States.svelte";
  import { senderName } from "./lib/format";
  import { ignored, numbered, pick } from "./lib/keys";
  import {
    act, announce, cursor, decideSender, folderList, folders, go, handle, here, keySheet, last, lists, live, loadAll, loadFolders, nameOf, refresh, replace, route,
    searchBack, selection, session, streams, toast, togglePile, barMenu, pageKeys,
  } from "./lib/state.svelte";
  import ClearablePage from "./pages/ClearablePage.svelte";
  import DecidePage from "./pages/DecidePage.svelte";
  import DraftsPage from "./pages/DraftsPage.svelte";
  import FilesPage from "./pages/FilesPage.svelte";
  import FolderPage from "./pages/FolderPage.svelte";
  import Login from "./pages/Login.svelte";
  import NewSendersPage from "./pages/NewSendersPage.svelte";
  import PilePage from "./pages/PilePage.svelte";
  import SearchPage from "./pages/SearchPage.svelte";
  import SignaturePage from "./pages/SignaturePage.svelte";
  import StoryPage from "./pages/StoryPage.svelte";
  import StreamPage from "./pages/StreamPage.svelte";
  import ThreadPage from "./pages/ThreadPage.svelte";

  /** The drive path an address under /drive names: /drive/Projects/Havenkwartier is /Projects/Havenkwartier. */
  function drivePath(rest: string): string {
    const segs = rest.split("/").filter(Boolean).map((x) => {
      try {
        return decodeURIComponent(x);
      } catch {
        return x;
      }
    });
    return "/" + segs.join("/");
  }

  /** Whether a drive path is in the person's own folder, People/<their account name>. */
  function ownFolder(path: string): boolean {
    const own = `/people/${session.user.toLowerCase()}`;
    const p = path.toLowerCase();
    return p === own || p.startsWith(own + "/");
  }

  const view = $derived.by(() => {
    if (route.path === "/login") return { page: "login" as const };
    // A booking page is for visitors without an account; it never asks who is signed in.
    const book = route.path.match(/^\/book\/([a-z2-7]+)$/);
    if (book) return { page: "book" as const, link: book[1], option: 0 };
    // So is a time offered in a mail: the same page in its offer mode, that time chosen.
    const offered = route.path.match(/^\/t\/([a-z2-7]+)\/([0-9]+)$/);
    if (offered) return { page: "book" as const, link: offered[1], option: Number(offered[2]) || 1 };
    // The booking page in a preview iframe of Settings › Booking link and the Admin page: no sign-in either.
    if (route.path === "/book-preview") return { page: "book" as const, link: "", option: 0, preview: true };
    if (route.path === "/settings/booking") return { page: "booking" as const };
    if (route.path === "/search") return { page: "search" as const };
    if (route.path === "/drafts") return { page: "drafts" as const };
    // Files is Attachments now; its old address lands there (an effect below rewrites it).
    if (route.path === "/attachments" || route.path === "/files") return { page: "files" as const };
    // The editor in the browser for one file of the drive: /document/Projects/Havenkwartier/offer.docx.
    const doc = route.path.match(/^\/document(\/.+)$/);
    if (doc) return { page: "document" as const, path: drivePath(doc[1]) };
    if (route.path === "/settings/documents") return { page: "opening" as const };
    const drive = route.path.match(/^\/drive(\/.*)?$/);
    if (drive) return { page: "drive" as const, path: drivePath(drive[1] ?? "") };
    if (route.path === "/calendar") return { page: "calendar" as const };
    if (route.path === "/calendar/plan") return { page: "plan" as const };
    if (route.path === "/contacts") return { page: "contacts" as const };
    if (route.path === "/settings/signature") return { page: "signature" as const };
    // The signature for everyone moved to the Admin page; its old address lands there.
    if (route.path === "/admin" || route.path === "/settings/signature/everyone") return { page: "admin" as const };
    if (route.path === "/admin/signature") return { page: "admin-signature" as const };
    const draft = route.path.match(/^\/compose(?:\/(.+))?$/);
    if (draft) return { page: "compose" as const, id: draft[1] ? decodeURIComponent(draft[1]) : "" };
    const m = route.path.match(/^\/(message|reply)\/(.+)$/);
    if (m) return { page: "thread" as const, id: decodeURIComponent(m[2]), focus: m[1] === "reply", trash: new URLSearchParams(route.search).get("trash") === "true" };
    const story = route.path.match(/^\/updates\/story\/(.+)$/);
    if (story) return { page: "story" as const, id: decodeURIComponent(story[1]) };
    const folder = route.path.match(/^\/folder\/(.+)$/);
    if (folder) return { page: "folder" as const, id: decodeURIComponent(folder[1]) };
    const sender = route.path.match(/^\/sender\/(.+)$/);
    if (sender) return { page: "sender" as const, addr: decodeURIComponent(sender[1]).toLowerCase() };
    const s = route.path.match(/^\/stream\/([a-z]+)$/)?.[1] as Stream | undefined;
    const known = s === "archive" || s === "trash" || streams.some((x) => x.key === s);
    return { page: "stream" as const, stream: s && known ? s : ("inbox" as Stream) };
  });
  const active = $derived(
    view.page === "stream" ? view.stream
    : view.page === "folder" ? view.id
    : view.page === "thread" ? (view.trash ? "trash" : view.focus ? "toreply" : "inbox")
    : view.page === "story" ? "updates"
    : view.page === "sender" ? "newsenders" : view.page === "drafts" || view.page === "compose" || view.page === "calendar" || view.page === "contacts" ? view.page
    : view.page === "files" ? "attachments"
    : view.page === "drive" || view.page === "document" ? (ownFolder(view.path) ? "drive-mine" : "drive")
    : view.page === "plan" ? "calendar" : view.page.startsWith("admin") ? "admin"
    : view.page.startsWith("signature") || view.page === "booking" || view.page === "opening" ? "settings" : "",
  );
  // The list a selection bar acts on, and which actions it offers there.
  const selectable = $derived(
    view.page === "folder" ? { items: folderList.items, kind: "folder" as const }
    : view.page === "stream" && view.stream !== "newsenders"
      ? {
          items: lists[view.stream].items,
          kind: ["archive", "trash", "toreply", "keep", "remind"].includes(view.stream) ? (view.stream as Exclude<Stream, "inbox" | "updates" | "receipts" | "newsenders">) : ("stream" as const),
        }
      : null,
  );

  const pageName = $derived(
    view.page === "stream" ? nameOf(view.stream)
    : view.page === "folder" ? (folders.items.find((f) => f.id === view.id)?.name ?? "Folder")
    : view.page === "story" ? "Updates"
    : view.page === "sender" ? "New senders" : view.page === "search" ? "Search" : view.page === "drafts" ? "Drafts" : view.page === "files" ? "Attachments" : view.page === "drive" || view.page === "document" ? "Drive"
    : view.page === "calendar" || view.page === "plan" ? "Calendar" : view.page === "contacts" ? "Contacts" : "Conversation",
  );

  // Each arrival at /compose is a new message: Write on an open draft starts a page of its own,
  // and the one it leaves saves its draft as it goes.
  let composeKey = $state(0);
  $effect(() => {
    if (route.path === "/compose") untrack(() => composeKey++);
  });

  // Search's back link returns to the last page before it.
  $effect(() => {
    if (view.page === "search" || view.page === "login" || view.page === "compose") return;
    searchBack.href = route.path + route.search;
    searchBack.label = pageName;
  });

  // The selected row (row 14 of the Mail canvas). Every list marks its rows with data-row (an id) and
  // data-label (what a screen reader hears); the keys walk them in the order the page shows them.
  const rows = () => [...document.querySelectorAll<HTMLElement>("main [data-row]")];
  const target = (r: HTMLElement) => (r.matches("a, [tabindex]") ? r : r.querySelector<HTMLElement>("a"));
  const heard = (rs: HTMLElement[], i: number) => `${rs[i].dataset.label}, ${i + 1} of ${rs.length}`;
  let away = false; // a page without rows, such as the open conversation, showed since the list

  // Keeps the selection on a row the list shows: the first on a page just opened; after a row
  // left, the one below it, or the one above at the end.
  function sync() {
    const rs = rows();
    if (!rs.length) {
      if (route.path !== cursor.path) away = true;
      return;
    }
    const arrived = away;
    away = false;
    const ids = rs.map((r) => r.dataset.row ?? "");
    if (cursor.path !== route.path) return void Object.assign(cursor, { path: route.path, id: ids[0], index: 0 });
    const i = pick(ids, cursor.id, cursor.index);
    const gone = ids[i] !== cursor.id;
    Object.assign(cursor, { id: ids[i], index: i });
    if (!gone || (document.activeElement && document.activeElement !== document.body)) return;
    target(rs[i])?.focus();
    live.text = `${arrived ? `Back in ${pageName}. ` : ""}${heard(rs, i)}`;
  }
  $effect(() => {
    const o = new MutationObserver(sync);
    o.observe(document.body, { childList: true, subtree: true });
    return () => o.disconnect();
  });
  // Tab and the selection are the same row: focus in a row selects it.
  function focusin(e: FocusEvent) {
    const r = (e.target as HTMLElement).closest<HTMLElement>("main [data-row]");
    if (!r) return;
    const rs = rows();
    Object.assign(cursor, { path: route.path, id: r.dataset.row ?? "", index: rs.indexOf(r) });
  }

  /** The conversation behind a row: its id is the message id the list shows. */
  const item = (id: string): Summary | undefined =>
    [...Object.values(lists), folderList].flatMap((l) => l.items).find((m) => m.id === id);
  const verbs: Record<string, Action> = { a: "archive", d: "delete", U: "unread" };
  const decisions: Record<string, Decision> = { y: "in", u: "updates", e: "receipts", x: "block" };

  // The one key handler of the web app: the keys of the sheet, never while typing in a field or with a modifier held.
  function key(e: KeyboardEvent) {
    if (!session.user || keySheet.open || ignored(e) || document.querySelector("[aria-modal=true]")) return;
    const k = e.key;
    const rs = rows();
    const i = rs.findIndex((r) => r.dataset.row === cursor.id);
    const row = rs[i];
    const m = row ? item(row.dataset.row ?? "") : undefined;
    const done = () => e.preventDefault();

    if (pageKeys.keys?.[k]) {
      // Calendar and Contacts: their own keys come before the list keys.
      done();
      pageKeys.keys[k]();
    } else if (here.reading?.[k]) {
      // The magazine and an opened story: their own keys come before the list keys.
      done();
      here.reading[k]();
    } else if (k === "j" || k === "k") {
      if (!rs.length) return;
      done();
      const n = Math.min(Math.max((i < 0 ? 0 : i) + (k === "j" ? 1 : -1), 0), rs.length - 1);
      Object.assign(cursor, { path: route.path, id: rs[n].dataset.row ?? "", index: n });
      target(rs[n])?.focus();
      rs[n].scrollIntoView({ block: "nearest" });
      live.text = heard(rs, n);
    } else if (k === "Enter") {
      // A focused link or button opens itself; from anywhere else ↵ opens the selected row.
      const t = e.target as HTMLElement;
      if (!row || (t !== document.body && !t.matches("[data-row]"))) return;
      done();
      (row.matches("a") ? row : row.querySelector<HTMLElement>("a"))?.click();
    } else if (k === "Escape") {
      const menu = document.querySelector<HTMLDetailsElement>("details[open]");
      if (menu) {
        menu.open = false;
        menu.querySelector<HTMLElement>("summary")?.focus();
      } else document.querySelector<HTMLElement>("main [data-back]")?.click();
    } else if (/^[1-7]$/.test(k)) {
      done();
      const s = numbered[Number(k) - 1];
      go(s === "inbox" ? "/" : `/stream/${s}`);
    } else if (k === "/") {
      done();
      const field = document.getElementById("search-q") as HTMLInputElement | null;
      if (field?.offsetParent) field.focus();
      else go("/search");
    } else if (k === "?") {
      done();
      keySheet.open = true;
    } else if (k === "R") {
      done();
      announce("Refreshing.");
      void refresh().then(loadFolders).then(() => announce("Up to date."));
    } else if (k === "c") {
      if (view.page === "compose") return;
      done();
      go("/compose");
    } else if (k === "z") {
      if (!last.undo) return;
      done();
      const u = last.undo;
      [last.undo, toast.text, toast.undo] = [null, "", null];
      u();
    } else if (view.page === "thread") {
      const f = here.thread?.[k];
      if (!f) return;
      done();
      f();
    } else if (here.reading) {
      // The magazine and an opened story: none of the conversation keys.
      return;
    } else if (view.page === "stream" && view.stream === "newsenders" && decisions[k]) {
      const addr = m?.from?.[0]?.email?.toLowerCase();
      if (!m || !addr) return;
      done();
      void decideSender(addr, senderName(m.from), decisions[k]);
    } else if (m && view.page !== "search" && view.page !== "calendar" && view.page !== "contacts" && !(view.page === "stream" && view.stream === "trash")) {
      conversationKey(k, m, done);
    }
  }

  // The keys on the selected conversation of a list; a, d, U, v, t and p act on the ticked ones when there are.
  function conversationKey(k: string, m: Summary, done: () => void) {
    const ticked = selectable ? selectable.items.filter((x) => selection.ids.includes(x.id)) : [];
    if (k === "r") {
      done();
      here.reply = true;
      go(`/message/${encodeURIComponent(m.id)}`);
    } else if (k === "t" || k === "p") {
      done();
      void togglePile(k === "t" ? "toreply" : "keep", ticked.length ? ticked : [m]);
    } else if (verbs[k]) {
      done();
      void act(verbs[k], ticked.length ? ticked : [m]);
    } else if (k === "s" && selectable) {
      done();
      selection.ids = selection.ids.includes(m.id) ? selection.ids.filter((x) => x !== m.id) : [...selection.ids, m.id];
    } else if (k === "v" && selectable) {
      // More opens on Move to in the selection bar; with nothing ticked it moves the selected row. That tick
      // is v's own: closing the menu without a pick takes it away, so a later a acts on the selected row.
      done();
      const own = !ticked.length;
      if (own) selection.ids = [m.id];
      barMenu.move = true;
      flushSync(); // the selection bar renders now, with More showing Move to
      const d = document.querySelector<HTMLDetailsElement>("[data-testid=selection-bar] details");
      if (!d) return;
      if (own) {
        const closed = () => {
          if (d.open) return;
          d.removeEventListener("toggle", closed);
          selection.ids = [];
        };
        d.addEventListener("toggle", closed);
      }
      d.open = true;
      d.querySelector<HTMLElement>("[role=menuitem]")?.focus();
    }
  }

  // Settings › Signature › Everyone moved to the Admin page: an old link or bookmark lands on its section.
  $effect(() => {
    if (route.path === "/settings/signature/everyone") replace("/admin#adm-sig");
    if (route.path === "/files") replace("/attachments" + route.search);
  });

  // Who is signed in decides between the login screen and the shell.
  $effect(() => {
    if (untrack(() => view.page) === "book") return;
    api.me().then(
      (me) => {
        session.user = me.user;
        session.admin = !!me.admin;
        session.checked = true;
        if (route.path === "/login") go("/");
        loadAll(view.page === "stream" ? view.stream : view.page === "sender" ? "newsenders" : "inbox");
      },
      (err) => {
        session.checked = true;
        if (err.status !== 401) handle(err);
        if (route.path !== "/login") go("/login");
      },
    );
  });

  async function logout() {
    try {
      await api.logout();
    } finally {
      session.user = "";
      go("/login");
    }
  }

  function nav(e: MouseEvent, href: string) {
    e.preventDefault();
    go(href);
  }
  const tabs = [
    { key: "inbox", label: "Inbox", href: "/" },
    { key: "toreply", label: "To reply", href: "/stream/toreply" },
    { key: "keep", label: "Keep", href: "/stream/keep" },
  ] as const;
</script>

<svelte:window onkeydown={key} onfocusin={focusin} />

<!-- A page chunk that does not load: an upgrade renamed it since this tab opened, or the connection dropped. A reload fetches the current app. -->
{#snippet unloaded()}
  <States title="This page did not load" text="Fluyo may have been updated since this tab opened, or the connection dropped. Try again to load the current version."
    art="unplugged" error={new ApiError(0, "The page did not load.", "")} onretry={() => location.reload()} />
{/snippet}

{#if view.page === "book"}
  {#await import("./pages/BookPage.svelte") then m}<m.default link={view.link} option={view.option} preview={"preview" in view && view.preview} />{:catch}{@render unloaded()}{/await}
{:else if view.page === "login"}
  <Login reason={new URLSearchParams(route.search).get("error") ?? ""} />
{:else if session.user}
  <div class="shell">
    <div class="side desktop-only"><Sidebar {active} onlogout={logout} /></div>
    <main class="page" class:bare={view.page === "document"}>
      <!-- The editor page's bar fills the top; the switch is on every other page. -->
      {#if view.page !== "document"}<div class="corner desktop-only"><AppearanceMenu /></div>{/if}
      <div class="topbar phone-only">
        <span class="wordmark t-wordmark"><Icon name="wave" class="icon-l" />fluyo</span>
        <span class="tools">
          <a href="/search" onclick={(e) => nav(e, "/search")} class="me find press focus" aria-label="Search all mail"><Icon name="search" class="icon-m" /></a>
          <AppearanceMenu />
          <a href="/settings/signature" onclick={(e) => nav(e, "/settings/signature")} class="me press focus" aria-label={`Settings for ${session.user}`}><Avatar person={session.user} size="m" self /></a>
        </span>
      </div>
      {#if selectable}<div class="selection"><SelectionBar items={selectable.items} kind={selectable.kind} /></div>{/if}
      {#if view.page === "search"}
        <SearchPage />
      {:else if view.page === "compose"}
        <!-- A new message and the key sheet load as chunks of their own: the Inbox never shows them. -->
        {#key composeKey}{#await import("./pages/ComposePage.svelte") then m}<m.default id={view.id} />{:catch}{@render unloaded()}{/await}{/key}
      {:else if view.page === "drafts"}
        <DraftsPage />
      {:else if view.page === "files"}
        <FilesPage />
      <!-- The drive loads as a chunk of its own, on the first visit: the Inbox load stays in budget. -->
      {:else if view.page === "drive"}
        {#await import("./pages/DrivePage.svelte") then m}<m.default path={view.path} />{:catch}{@render unloaded()}{/await}
      <!-- The editor in the browser and Settings › Opening documents load as chunks of their own. -->
      {:else if view.page === "document"}
        {#key view.path}{#await import("./pages/DocumentPage.svelte") then m}<m.default path={view.path} />{:catch}{@render unloaded()}{/await}{/key}
      {:else if view.page === "opening"}
        {#await import("./pages/OpeningPage.svelte") then m}<m.default />{:catch}{@render unloaded()}{/await}
      <!-- Calendar, Plan a meeting and Contacts load as chunks of their own, on the first visit: the Inbox load stays in budget. -->
      {:else if view.page === "calendar"}
        {#await import("./pages/CalendarPage.svelte") then m}<m.default />{:catch}{@render unloaded()}{/await}
      {:else if view.page === "plan"}
        {#await import("./pages/PlanPage.svelte") then m}<m.default />{:catch}{@render unloaded()}{/await}
      {:else if view.page === "contacts"}
        {#await import("./pages/ContactsPage.svelte") then m}<m.default />{:catch}{@render unloaded()}{/await}
      {:else if view.page === "signature"}
        <SignaturePage onlogout={logout} />
      <!-- Admin and its signature editor load as chunks of their own: only admins open them. -->
      {:else if view.page === "admin"}
        {#await import("./pages/AdminPage.svelte") then m}<m.default />{:catch}{@render unloaded()}{/await}
      {:else if view.page === "admin-signature"}
        {#await import("./pages/SignatureAdminPage.svelte") then m}<m.default />{:catch}{@render unloaded()}{/await}
      {:else if view.page === "booking"}
        {#await import("./pages/BookingSettingsPage.svelte") then m}<m.default />{:catch}{@render unloaded()}{/await}
      {:else if view.page === "thread"}
        <ThreadPage id={view.id} focus={view.focus} trash={view.trash} onsent={announce} />
      {:else if view.page === "story"}
        <StoryPage id={view.id} />
      {:else if view.page === "folder"}
        <FolderPage kind="folder" id={view.id} />
      {:else if view.stream === "archive" || view.stream === "trash"}
        <FolderPage kind={view.stream} />
      {:else if view.page === "sender"}
        <DecidePage addr={view.addr} />
      {:else if view.stream === "newsenders"}
        <NewSendersPage />
      {:else if view.stream === "updates" || view.stream === "receipts"}
        <ClearablePage stream={view.stream} />
      {:else if view.stream === "toreply" || view.stream === "keep" || view.stream === "remind"}
        <PilePage pile={view.stream} />
      {:else}
        <StreamPage stream={view.stream} />
      {/if}
      <!-- The one polite live region: the status line, and where the selection went. -->
      <div role="status" class="live">
        {#if toast.text}
          <div class="status fade-in" data-testid="status-line">
            <span class="status-text">{toast.text}{#if toast.undo && toast.label === "Undo"}<span class="sr">&#32;Undo with z.</span>{/if}</span>
            {#if toast.undo}
              <button type="button" class="undo press focus" onclick={() => { const u = toast.undo; toast.text = ""; toast.undo = null; last.undo = null; u?.(); }}>
                {toast.label}{#if toast.label === "Undo"}<kbd class="key t-caption z desktop-only" aria-hidden="true">z</kbd>{/if}
              </button>
            {/if}
          </div>
        {/if}
        <span class="sr" data-testid="selection-said">{live.text}</span>
      </div>
    </main>
    {#if keySheet.open}{#await import("./components/KeySheet.svelte") then m}<m.default onclose={() => (keySheet.open = false)} />{:catch}{@render unloaded()}{/await}{/if}
    <nav aria-label="Main" class="tabbar phone-only">
      {#each tabs as t (t.key)}
        <a href={t.href} onclick={(e) => nav(e, t.href)} aria-current={active === t.key ? "page" : undefined} class="tab press focus" class:on={active === t.key}>
          <span class="pill"><Icon name={t.key} class="icon-m" /></span>{t.label}
        </a>
      {/each}
      <a href="/compose" onclick={(e) => nav(e, "/compose")} aria-current={active === "compose" ? "page" : undefined} class="tab press focus" class:on={active === "compose"} data-testid="write-tab">
        <span class="pill write"><Icon name="write" class="icon-m" /></span>Write
      </a>
    </nav>
  </div>
{/if}

<style>
  .shell { min-height: 100vh; display: flex; align-items: stretch; }
  .side { flex: 0 0 var(--sidebar-width); }
  .page { position: relative; }
  /* The editor in the browser takes the whole page beside the sidebar. */
  .page.bare { padding: 0; }
  .corner { position: absolute; top: var(--space-2); right: var(--space-4); z-index: 5; }
  .selection { position: sticky; top: var(--space-4); z-index: 5; max-width: var(--content-max); margin: 0 auto; }
  .selection:not(:empty) { margin-bottom: var(--space-6); }
  .topbar { align-items: center; justify-content: space-between; margin-bottom: var(--space-6); }
  .wordmark { display: flex; align-items: center; gap: var(--space-2); }
  .wordmark :global(svg) { color: var(--accent); }
  .tools { display: flex; align-items: center; gap: var(--space-2); }
  .find { display: flex; align-items: center; justify-content: center; width: var(--control-l); height: var(--control-l); color: var(--ink-2); }
  .me { padding: var(--space-1); border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; cursor: pointer; }
  .live { position: fixed; left: 50%; bottom: var(--status-bottom); transform: translateX(-50%); z-index: 9; width: max-content; max-width: calc(100% - var(--space-8)); }
  .status {
    display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-4); padding: var(--space-3) var(--space-4) var(--space-3) var(--space-6);
    border-radius: var(--radius-card); background: var(--toast); color: var(--on-toast); box-shadow: var(--shadow-toast);
    font-size: var(--ui-size);
  }
  .status-text { flex: 1 1 auto; }
  .undo {
    min-height: var(--control-s); padding: 0 var(--space-4); border: var(--hairline) solid var(--toast-border); border-radius: var(--radius-pill);
    display: inline-flex; align-items: center; gap: var(--space-2);
    background: transparent; color: var(--on-toast); font-size: var(--small-size); font-weight: var(--ui-weight); cursor: pointer;
  }
  .z { border-radius: var(--radius-pill); border-color: transparent; background: var(--on-toast); color: var(--toast); }
  .tabbar {
    position: fixed; left: 0; right: 0; bottom: 0; z-index: 5;
    padding: var(--space-2) var(--space-2) var(--space-6);
    background: var(--surface); border-top: var(--hairline) solid var(--border);
  }
  .tab {
    flex: 1 1 0; display: flex; flex-direction: column; align-items: center; gap: var(--space-1);
    min-height: calc(var(--control-l) + var(--space-2)); border: var(--hairline) solid transparent; border-radius: var(--radius-input);
    color: var(--ink-2); text-decoration: none; font-size: var(--caption-size); font-weight: var(--ui-weight);
  }
  .tab.on { color: var(--ink); font-weight: var(--body-strong-weight); }
  .pill { display: flex; align-items: center; justify-content: center; width: var(--tab-pill-w); height: var(--tab-pill-h); border-radius: var(--radius-pill); }
  .on .pill { background: var(--accent-tint); }
  .write, .on .write { background: var(--accent); color: var(--on-accent); }
</style>
