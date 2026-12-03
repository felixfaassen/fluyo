<script lang="ts">
  import Avatar from "./components/Avatar.svelte";
  import Icon from "./components/Icon.svelte";
  import Sidebar from "./components/Sidebar.svelte";
  import { api, type Stream } from "./lib/api";
  import { announce, go, handle, loadAll, route, session, streams, toast } from "./lib/state.svelte";
  import ClearablePage from "./pages/ClearablePage.svelte";
  import DecidePage from "./pages/DecidePage.svelte";
  import Login from "./pages/Login.svelte";
  import NewSendersPage from "./pages/NewSendersPage.svelte";
  import PilePage from "./pages/PilePage.svelte";
  import StreamPage from "./pages/StreamPage.svelte";
  import ThreadPage from "./pages/ThreadPage.svelte";

  const view = $derived.by(() => {
    if (route.path === "/login") return { page: "login" as const };
    const m = route.path.match(/^\/(message|reply)\/(.+)$/);
    if (m) return { page: "thread" as const, id: decodeURIComponent(m[2]), focus: m[1] === "reply" };
    const sender = route.path.match(/^\/sender\/(.+)$/);
    if (sender) return { page: "sender" as const, addr: decodeURIComponent(sender[1]).toLowerCase() };
    const s = route.path.match(/^\/stream\/([a-z]+)$/)?.[1] as Stream | undefined;
    return { page: "stream" as const, stream: s && streams.some((x) => x.key === s) ? s : ("inbox" as Stream) };
  });
  const active = $derived(
    view.page === "stream" ? view.stream : view.page === "thread" ? (view.focus ? "toreply" : "inbox") : view.page === "sender" ? "newsenders" : "",
  );

  // Who is signed in decides between the login screen and the shell.
  $effect(() => {
    api.me().then(
      (me) => {
        session.user = me.user;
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

{#if view.page === "login"}
  <Login reason={new URLSearchParams(route.search).get("error") ?? ""} />
{:else if session.user}
  <div class="shell">
    <div class="side desktop-only"><Sidebar {active} onlogout={logout} /></div>
    <main class="page">
      <div class="topbar phone-only">
        <span class="wordmark t-wordmark"><Icon name="wave" class="icon-l" />fluyo</span>
        <button type="button" class="me press focus" aria-label={`Sign out ${session.user}`} onclick={logout}><Avatar person={session.user} size="m" self /></button>
      </div>
      {#if view.page === "thread"}
        <ThreadPage id={view.id} focus={view.focus} onsent={announce} />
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
      {#if toast.text}
        <div class="status fade-in" role="status" data-testid="status-line">
          <span class="status-text">{toast.text}</span>
          {#if toast.undo}<button type="button" class="undo press focus" onclick={() => { const u = toast.undo; toast.text = ""; toast.undo = null; u?.(); }}>{toast.label}</button>{/if}
        </div>
      {/if}
    </main>
    <nav aria-label="Main" class="tabbar phone-only">
      {#each tabs as t (t.key)}
        <a href={t.href} onclick={(e) => nav(e, t.href)} aria-current={active === t.key ? "page" : undefined} class="tab press focus" class:on={active === t.key}>
          <span class="pill"><Icon name={t.key} class="icon-m" /></span>{t.label}
        </a>
      {/each}
      <span class="tab placeholder" aria-disabled="true" title="Coming in a later release"><span class="pill write"><Icon name="write" class="icon-m" /></span>Write</span>
    </nav>
  </div>
{/if}

<style>
  .shell { min-height: 100vh; display: flex; align-items: stretch; }
  .side { flex: 0 0 var(--sidebar-width); }
  .topbar { align-items: center; justify-content: space-between; margin-bottom: var(--space-6); }
  .wordmark { display: flex; align-items: center; gap: var(--space-2); }
  .wordmark :global(svg) { color: var(--accent); }
  .me { padding: var(--space-1); border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; cursor: pointer; }
  .status {
    position: fixed; left: 50%; bottom: var(--status-bottom); transform: translateX(-50%); z-index: 6;
    display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-4);
    width: max-content; max-width: calc(100% - var(--space-8)); padding: var(--space-3) var(--space-4) var(--space-3) var(--space-6);
    border-radius: var(--radius-card); background: var(--toast); color: var(--on-toast); box-shadow: var(--shadow-toast);
    font-size: var(--ui-size);
  }
  .status-text { flex: 1 1 auto; }
  .undo {
    min-height: var(--control-s); padding: 0 var(--space-4); border: var(--hairline) solid var(--toast-border); border-radius: var(--radius-pill);
    background: transparent; color: var(--on-toast); font-size: var(--small-size); font-weight: var(--ui-weight); cursor: pointer;
  }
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
  .write { background: var(--accent); color: var(--on-accent); }
  .placeholder { opacity: .55; }
</style>
