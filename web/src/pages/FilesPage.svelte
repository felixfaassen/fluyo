<script lang="ts">
  import { untrack } from "svelte";
  import Avatar from "../components/Avatar.svelte";
  import Icon from "../components/Icon.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { api, type ApiError, type FileKind, type FilesPage, type MailFile } from "../lib/api";
  import { fill, fileSize, kinds, merge, rowId } from "../lib/files";
  import { listTime, senderName } from "../lib/format";
  import { latest, marks, words as wordsOf } from "../lib/search";
  import { cursor, go, handle, replace, route } from "../lib/state.svelte";

  // Row 8 of the Mail canvas: every file people sent, newest first, by type and by a search. The address
  // holds both (/attachments?q=&kind=), so a conversation opened and Back come back to them.
  const page = 50;
  const s = $derived.by(() => {
    const p = new URLSearchParams(route.search);
    const k = p.get("kind") ?? "";
    return { q: p.get("q") ?? "", kind: (kinds.some((x) => x.key === k) ? k : "") as FileKind | "" };
  });
  const hrefOf = (q: string, kind: string) => {
    const p = new URLSearchParams();
    if (q.trim()) p.set("q", q.trim());
    if (kind) p.set("kind", kind);
    return `/attachments${p.size ? `?${p}` : ""}`;
  };
  const words = $derived(wordsOf(s.q));

  let text = $state("");
  let input: HTMLInputElement;
  $effect(() => {
    if (document.activeElement !== input) text = s.q;
  });
  let timer: ReturnType<typeof setTimeout> | undefined;
  function typing() {
    clearTimeout(timer);
    timer = setTimeout(() => replace(hrefOf(text, s.kind)), 250);
  }
  $effect(() => () => clearTimeout(timer));
  const firstRow = () => document.querySelector<HTMLElement>("main [data-row] a")?.focus();
  function keydown(e: KeyboardEvent) {
    if (e.key === "ArrowDown" || e.key === "Enter") {
      e.preventDefault();
      clearTimeout(timer);
      replace(hrefOf(text, s.kind));
      if (text.trim() === s.q && items.length) firstRow();
    } else if (e.key === "Escape") {
      e.preventDefault();
      if (text) {
        text = "";
        replace(hrefOf("", s.kind));
      } else input.blur();
    }
  }

  let items = $state<MailFile[]>([]);
  let next = $state(""); // the cursor of the next page; empty at the end of the list
  let loading = $state(false);
  let further = $state(false); // a page came without enough files: the server looks through older mail
  let error = $state<ApiError | null>(null);
  let tries = $state(0);
  // One load in flight: a newer search or type aborts it, so an older answer never shows.
  const run = latest<FilesPage>();
  $effect(() => () => run.cancel());

  function load(from: string) {
    const { q, kind } = s;
    [loading, error] = [true, null];
    fill(run, (c, signal) => api.files(q, kind, c, page, signal), from, page, (fs, n) => {
      items = merge(items, fs);
      next = n;
      further = !!n && items.length < page;
    }).then(
      (end) => {
        if (end !== null) [loading, further] = [false, false];
      },
      (err) => ([error, loading, further] = [handle(err), false, false]),
    );
  }
  $effect(() => {
    void s;
    void tries;
    untrack(() => {
      [items, next] = [[], ""];
      load("");
    });
  });

  // The next page loads as the end of the list comes into view.
  let end = $state<HTMLElement>();
  $effect(() => {
    if (!end || loading) return; // a new observer reports at once whether the end is still in view
    const o = new IntersectionObserver((es) => {
      if (es[0].isIntersecting && next && !loading && !error) load(next);
    }, { rootMargin: "50%" });
    o.observe(end);
    return () => o.disconnect();
  });

  const kindName = $derived(kinds.find((k) => k.key === s.kind)?.label);
  const heading = $derived(
    s.q ? `${items.length === 1 ? "1 file" : `${items.length} files`} with “${s.q}”${next ? " so far" : ""}, newest first` : kindName ? `${kindName}, newest first` : "Newest first",
  );
  const empty = $derived(!items.length && !loading && !error);

  const open = (f: MailFile) => `/message/${encodeURIComponent(f.messageId)}`;
  function follow(e: MouseEvent, href: string) {
    if (e.metaKey || e.ctrlKey || e.shiftKey) return;
    e.preventDefault();
    go(href);
  }
  const tile = (k: FileKind) => kinds.find((x) => x.key === k)?.tile ?? "FILE";
</script>

{#snippet hl(text: string)}{#each marks(text, words) as p, i (i)}{#if p.hit}<mark>{p.t}</mark>{:else}{p.t}{/if}{/each}{/snippet}

<div class="column">
  <header class="title">
    <h1 class="t-display-xl page-title">Attachments</h1>
    <p class="muted">Every attachment from your mail, in one place.</p>
  </header>

  <div class="tools">
    <form role="search" class="field focus-within" onsubmit={(e) => e.preventDefault()}>
      <Icon name="search" />
      <input bind:this={input} bind:value={text} oninput={typing} onkeydown={keydown} type="search" id="search-q" aria-label="Search attachments"
        placeholder="Search by file name, sender or what's inside" autocomplete="off" enterkeyhint="search" aria-keyshortcuts="/" />
      {#if text}<button type="button" class="clear press focus" aria-label="Clear the search" onclick={() => { text = ""; replace(hrefOf("", s.kind)); input.focus(); }}><Icon name="close" /></button>
      {:else}<kbd class="key t-caption desktop-only" aria-hidden="true">/</kbd>{/if}
    </form>
    <div role="group" aria-label="File type" class="chips">
      {#each [{ key: "", label: "All" }, ...kinds] as k (k.key)}
        <button type="button" class="chip press focus" class:on={s.kind === k.key} aria-pressed={s.kind === k.key}
          onclick={() => { clearTimeout(timer); replace(hrefOf(text, k.key)); }}>{k.label}</button>
      {/each}
    </div>
  </div>

  {#if error && !items.length}
    <States title="Attachments did not load" text="Fluyo could not reach the mail server. Your mail is safe. Try again in a moment." {error} onretry={() => tries++} />
  {:else if !items.length && loading}
    <section aria-busy="true" class="group">
      <h2 class="section-title" aria-live="polite">{further ? "Looking further…" : "Loading files"}</h2>
      <Skeleton label="Loading files" />
    </section>
  {:else if empty && (s.q || s.kind)}
    <States title={s.q ? `No files match “${s.q}”` : `No ${kindName?.toLowerCase()} yet`}
      text={s.q ? "Search looks at file names, senders and what's inside PDF and Office files. Try part of a name, or a sender's first name." : "Files of this type show here when someone sends you one."}
      action={s.q ? "Clear the search" : "Show all files"} href={s.q ? hrefOf("", s.kind) : hrefOf(s.q, "")} />
  {:else if empty}
    <States title="No files yet" art="letter" text="When someone sends you an attachment, it shows here, newest first, with who sent it and the conversation it came with." />
  {:else}
    <section aria-labelledby="files-h" class="group" aria-busy={loading}>
      <h2 id="files-h" class="section-title" aria-live="polite">{heading}</h2>
      <div class="card list">
        {#each items as f, i (rowId(f, i))}
          {@const who = senderName(f.from)}
          <div class="row" class:row-sel={cursor.id === rowId(f, i)} data-row={rowId(f, i)} data-label={`${f.name}, from ${who}`} data-testid="file-row">
            <span class="tile t-caption {f.kind}" aria-hidden="true">{tile(f.kind)}</span>
            <span class="text">
              <a href={open(f)} onclick={(e) => follow(e, open(f))} class="name focus">{@render hl(f.name)}</a>
              <span class="meta t-small muted">
                <span class="desktop-only">{fileSize(f.size)}</span><span class="desktop-only" aria-hidden="true">·</span>
                <span class="who"><Avatar person={who} size="xs" />{@render hl(who)}<span class="phone-only">· {listTime(f.receivedAt, new Date())}</span></span>
                <span class="desktop-only" aria-hidden="true">·</span>
                <a href={open(f)} onclick={(e) => follow(e, open(f))} tabindex="-1" class="subject ellipsis">{f.subject || "(no subject)"}</a>
              </span>
              {#if f.inside}<span class="t-small muted" data-testid="inside">Found inside this mail's files</span>{/if}
            </span>
            <span class="end">
              <span class="t-small muted date desktop-only">{listTime(f.receivedAt, new Date())}</span>
              <a href={api.fileHref(f)} download={f.name} class="download press focus" aria-label={`Download ${f.name}`} data-testid="download"><Icon name="download" /></a>
            </span>
          </div>
        {/each}
      </div>
      {#if next}
        <div bind:this={end} aria-busy="true">
          {#if loading}<p class="t-small muted" aria-live="polite">{further || s.q || s.kind ? "Looking further…" : "Loading older files"}</p>{/if}
          {#if error}<p class="t-small muted retry" role="alert">Older files did not load. <button type="button" class="btn btn-s press focus" onclick={() => next && load(next)}>Try again</button></p>{/if}
        </div>
      {/if}
      {#if s.q && !next}<p class="t-small muted">Search looks at file names, senders and what's inside PDF and Office files, in every stream, pile and the Archive.</p>{/if}
    </section>
  {/if}
</div>

<style>
  .title { display: flex; flex-direction: column; gap: var(--space-1); }
  .tools { display: flex; flex-direction: column; gap: var(--space-4); }
  .field {
    display: flex; align-items: center; gap: var(--space-2); min-height: var(--control-l); padding: 0 var(--space-3) 0 var(--space-4);
    border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); background: var(--surface); color: var(--muted);
  }
  .field input { flex: 1 1 auto; min-width: 0; min-height: var(--control-m); border: 0; background: transparent; color: var(--ink); font: inherit; outline: none; }
  .field input::-webkit-search-cancel-button { display: none; }
  .clear {
    display: flex; align-items: center; justify-content: center; width: var(--control-s); height: var(--control-s); padding: 0;
    border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: var(--ink-2); cursor: pointer;
  }
  .chips { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .chip {
    display: inline-flex; align-items: center; min-height: var(--control-s); padding: 0 var(--space-4);
    border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); background: var(--surface); color: var(--ink);
    font: inherit; font-size: var(--small-size); font-weight: var(--ui-weight); cursor: pointer;
  }
  .chip.on { background: var(--accent); border-color: var(--accent); color: var(--on-accent); }
  .retry { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .group { display: flex; flex-direction: column; gap: var(--space-3); }
  .list { display: flex; flex-direction: column; overflow: hidden; }
  .row {
    display: grid; grid-template-columns: var(--avatar-l) minmax(0, 1fr) auto; gap: var(--space-4); align-items: center;
    padding: var(--space-3) var(--space-5); border: var(--hairline) solid transparent; border-top-color: var(--divider);
  }
  .row:first-child { border-top-color: transparent; }
  .tile {
    display: flex; align-items: center; justify-content: center; width: var(--avatar-l); height: var(--avatar-l);
    border-radius: var(--radius-input); font-weight: var(--body-strong-weight); background: var(--divider); color: var(--ink-2);
  }
  .tile.pdf { background: var(--status-remind-bg); color: var(--status-remind-fg); }
  .tile.image { background: var(--avatar-green); color: var(--avatar-green-ink); }
  .tile.sheet { background: var(--avatar-teal); color: var(--avatar-teal-ink); }
  .tile.doc { background: var(--accent-tint); color: var(--accent-ink); }
  .text { display: flex; flex-direction: column; gap: var(--space-1); min-width: 0; }
  .name {
    align-self: flex-start; max-width: 100%; border: var(--hairline) solid transparent; border-radius: var(--radius-input);
    color: var(--ink); font-weight: var(--ui-weight); text-decoration: none; overflow-wrap: anywhere;
  }
  .meta { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-1) var(--space-2); min-width: 0; }
  .who { display: inline-flex; align-items: center; gap: var(--space-2); }
  .subject { min-width: 0; max-width: 100%; color: var(--ink-2); text-decoration: none; }
  .end { display: flex; align-items: center; gap: var(--space-3); }
  .date { white-space: nowrap; }
  .download {
    display: flex; align-items: center; justify-content: center; width: var(--control-m); height: var(--control-m);
    border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); background: var(--surface); color: var(--ink);
  }
  mark { padding: 0; border-radius: var(--hairline); background: var(--accent-tint); color: var(--accent-ink); }
  /* The keys focus the file name; the selected row's frame (row-sel in app.css) is its focus mark. */
  @media (hover: hover) { .row.row-sel .name.focus:focus-visible { border-color: transparent !important; box-shadow: none; } }
</style>
