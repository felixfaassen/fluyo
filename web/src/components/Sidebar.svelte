<script lang="ts">
  import type { Stream } from "../lib/api";
  import { drafts, folders, go, invites, lists, nav, session } from "../lib/state.svelte";
  import Avatar from "./Avatar.svelte";
  import Icon from "./Icon.svelte";
  import NavItem from "./NavItem.svelte";

  // active is a stream, archive, trash, the id of an open folder, or a page: drive, drive-mine, attachments.
  let { active, onlogout }: { active: string; onlogout: () => void } = $props();
  const made = $derived(folders.items.filter((f) => !f.role));
  const mine = $derived(`/drive/People/${encodeURIComponent(session.user.toLowerCase())}`);

  const count = (s: Stream) => lists[s].items.length;
  const unread = $derived(lists.inbox.items.filter((m) => m.unread).length);
</script>

<nav aria-label="Mail" class="sidebar">
  <span class="wordmark t-wordmark"><Icon name="wave" class="icon-l" />fluyo</span>
  <a href="/compose" class="btn btn-primary btn-l press focus write" aria-current={active === "compose" ? "page" : undefined} aria-keyshortcuts="c"
    onclick={(e) => { if (!e.metaKey && !e.ctrlKey && !e.shiftKey) { e.preventDefault(); go("/compose"); } }} data-testid="write"><Icon name="write" />Write</a>

  <div class="group">
    <span class="section-title label">Streams</span>
    <div class="items">
      <NavItem href="/" icon="inbox" label="Inbox" current={active === "inbox"} count={unread} />
      <NavItem href="/stream/updates" icon="updates" label="Updates" current={active === "updates"} />
      <NavItem href="/stream/receipts" icon="receipts" label="Receipts" current={active === "receipts"} />
      <NavItem href="/stream/newsenders" icon="newsenders" label="New senders" current={active === "newsenders"} count={count("newsenders")} badge />
    </div>
  </div>

  <div class="group">
    <span class="section-title label">Piles</span>
    <div class="items">
      <NavItem href="/stream/toreply" icon="toreply" label="To reply" current={active === "toreply"} count={count("toreply")} />
      <NavItem href="/stream/keep" icon="keep" label="Keep" current={active === "keep"} count={count("keep")} />
      <NavItem href="/stream/remind" icon="remind" label="Remind me" current={active === "remind"} count={count("remind")} />
      <NavItem href="/attachments" icon="attach" label="Attachments" current={active === "attachments"} />
      <NavItem href="/stream/archive" icon="archive" label="Archive" current={active === "archive"} />
      <NavItem href="/stream/trash" icon="trash" label="Trash" current={active === "trash"} />
      <NavItem href="/drafts" icon="drafts" label="Drafts" current={active === "drafts"} count={drafts.items.length} />
    </div>
  </div>

  <div class="group">
    <span class="section-title label">Plan</span>
    <div class="items">
      <NavItem href="/calendar" icon="calendar" label="Calendar" current={active === "calendar"} count={invites.count} />
      <NavItem href="/contacts" icon="contacts" label="Contacts" current={active === "contacts"} />
      <NavItem icon="board" label="Board" />
    </div>
  </div>

  <!-- The drive: All folders and your own; the top-level folders are listed on the page, so the sidebar keeps its size. -->
  <div class="group">
    <span class="section-title label">Drive</span>
    <div class="items">
      <NavItem href="/drive" icon="folder" label="All folders" current={active === "drive"} />
      <NavItem href={mine} icon="folder" label="Your folder" current={active === "drive-mine"} />
      <NavItem icon="link" label="Shared links" />
    </div>
  </div>

  {#if made.length}
    <div class="group">
      <span class="section-title label">Folders</span>
      <div class="items">
        {#each made as f (f.id)}<NavItem href={`/folder/${encodeURIComponent(f.id)}`} icon="folder" label={f.name} current={active === f.id} />{/each}
      </div>
    </div>
  {/if}

  <div class="end">
    {#if session.admin}<div class="items"><NavItem href="/admin" icon="admin" label="Admin" current={active === "admin"} /></div>{/if}
    <div class="me">
      <a href="/settings/signature" onclick={(e) => nav(e, "/settings/signature")} class="account press focus" aria-label={`Settings for ${session.user}`} aria-current={active === "settings" ? "page" : undefined}>
        <Avatar person={session.user} size="m" self />
        <span class="who t-ui ellipsis">{session.user}</span>
      </a>
      <button type="button" class="btn btn-ghost btn-s press focus" onclick={onlogout}>Sign out</button>
    </div>
  </div>
</nav>

<style>
  .sidebar {
    position: sticky; top: 0; min-height: 100vh;
    display: flex; flex-direction: column; gap: var(--space-7);
    padding: var(--space-7) var(--space-5);
    background: var(--ground-sidebar);
  }
  .write { justify-content: center; text-decoration: none; }
  .wordmark { display: flex; align-items: center; gap: var(--space-2); padding: 0 var(--space-3); }
  .wordmark :global(svg) { color: var(--accent); }
  .group { display: flex; flex-direction: column; gap: var(--space-2); }
  .label { padding: 0 var(--space-3); }
  .items { display: flex; flex-direction: column; gap: var(--hairline); }
  .end { margin-top: auto; display: flex; flex-direction: column; gap: var(--space-4); }
  .me { display: flex; align-items: center; gap: var(--space-3); padding: var(--space-1); }
  .who { flex: 1; min-width: 0; }
  .account {
    flex: 1; min-width: 0; display: flex; align-items: center; gap: var(--space-3); padding: var(--space-1);
    border: var(--hairline) solid transparent; border-radius: var(--radius-input); text-decoration: none; color: var(--ink);
  }
  .account[aria-current="page"] { background: var(--surface); }
</style>
