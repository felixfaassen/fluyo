<script lang="ts">
  import { tick, untrack } from "svelte";
  import Icon from "../components/Icon.svelte";
  import SearchRow from "../components/SearchRow.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { api, type ApiError, type Search, type Summary } from "../lib/api";
  import { isOperator, latest, places, tokens, words as wordsOf, withoutOperators } from "../lib/search";
  import { folders, go, handle, replace, route, searchBack } from "../lib/state.svelte";

  // Row 13 of the Mail canvas: search all mail. The address holds the search (/search?q=&from=&has=attachment&in=),
  // so a result opened and Back come back to it.
  const hrefOf = (s: Search) => {
    const p = new URLSearchParams();
    if (s.q) p.set("q", s.q);
    if (s.from) p.set("from", s.from);
    if (s.hasAttachment) p.set("has", "attachment");
    if (s.in) p.set("in", s.in);
    return `/search${p.size ? `?${p}` : ""}`;
  };
  const s = $derived.by((): Search => {
    const p = new URLSearchParams(route.search);
    return { q: p.get("q") ?? "", from: p.get("from") ?? "", hasAttachment: p.get("has") === "attachment", in: p.get("in") ?? "" };
  });
  const words = $derived(wordsOf(s.q));
  const typed = $derived(withoutOperators(s.q).trim());
  const empty = $derived(!s.q.trim() && !s.from && !s.hasAttachment && !s.in);

  let text = $state("");
  let input: HTMLInputElement;
  // The field follows the address when it changes from elsewhere: the sidebar, Back.
  $effect(() => {
    if (document.activeElement !== input) text = s.q;
  });
  $effect(() => {
    if (!untrack(() => s.q)) input.focus();
  });

  let timer: ReturnType<typeof setTimeout> | undefined;
  let entering = false; // ↵ or ↓ came before the answer for the text: focus its first row once it is on screen
  function typing() {
    entering = false;
    clearTimeout(timer);
    timer = setTimeout(() => replace(hrefOf({ ...s, q: text })), 250);
  }
  // A pending replace after the page closed would bring /search back over the page opened.
  $effect(() => () => clearTimeout(timer));
  // ↵ and ↓ search what is typed now and move into the results, where j and k walk them; esc goes back.
  const firstRow = () => document.querySelector<HTMLElement>("main [data-row]")?.focus();
  function into() {
    const answered = text === s.q && !loading; // the rows on screen are the answer for this text
    clearTimeout(timer);
    replace(hrefOf({ ...s, q: text }));
    if (answered) firstRow();
    else entering = true;
  }
  function submit(e: SubmitEvent) {
    e.preventDefault();
    into();
  }
  function keydown(e: KeyboardEvent) {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      into();
    } else if (e.key === "Escape") {
      e.preventDefault();
      clearTimeout(timer);
      text = "";
      // This entry was pushed by the app: Back is the page before, without a new history entry.
      if (history.state?.app) history.back();
      else go(searchBack.href);
    }
  }
  const set = (change: Partial<Search>) => {
    clearTimeout(timer);
    replace(hrefOf({ ...s, q: text, ...change }));
  };

  let items = $state<Summary[]>([]);
  let loading = $state(false);
  let error = $state<ApiError | null>(null);
  let shown = $state(""); // the typed words of the results on screen, while a newer search runs
  let slow = $state(false); // the first try failed; the results on screen stay while it tries again
  let tries = $state(0);
  // One search in flight: a newer one aborts it, so typing that outruns the server never shows an older answer.
  const run = latest<Summary[]>();
  $effect(() => () => run.cancel());
  $effect(() => {
    const q = { ...s };
    void tries;
    if (empty) {
      run.cancel();
      [items, loading, error, slow] = [[], false, null, false];
      return;
    }
    loading = true;
    error = null;
    slow = false;
    run((signal) => api.search(q, 50, signal), () => (slow = true)).then(
      (r) => {
        if (!r) return;
        [items, loading, slow, shown] = [r, false, false, withoutOperators(q.q).trim()];
        if (entering) void tick().then(firstRow);
        entering = false;
      },
      (err) => ([error, loading, slow, entering] = [handle(err), false, false, false]),
    );
  });

  // The senders in the results, for the From filter.
  const senders = $derived(
    [...new Map(items.flatMap((m) => (m.participants?.length ? m.participants : (m.from ?? []))).map((a) => [a.email.toLowerCase(), a])).values()].slice(0, 8),
  );
  const fromName = $derived(senders.find((a) => a.email === s.from)?.name || s.from);
  const madeFolders = $derived(folders.items.filter((f) => !f.role));
  const inName = $derived(places.find((p) => p.key === s.in)?.name ?? madeFolders.find((f) => f.id === s.in || f.name === s.in)?.name ?? s.in);

  // The empty state's button takes out the filters: the picked ones, else the typed operators.
  const clear = $derived.by(() => {
    const picked = [s.from && "sender", s.hasAttachment && "attachment", s.in && "place"].filter(Boolean);
    if (picked.length) return { label: picked.length === 1 ? `Clear the ${picked[0]} filter` : "Clear the filters", href: hrefOf({ q: s.q }) };
    if (tokens(s.q).some(isOperator)) return { label: "Clear the filters", href: hrefOf({ q: typed }) };
    return null;
  });

  let fromMenu: HTMLDetailsElement;
  let inMenu: HTMLDetailsElement;
  function pick(menu: HTMLDetailsElement, change: Partial<Search>) {
    menu.open = false;
    set(change);
  }
  function back(e: MouseEvent) {
    e.preventDefault();
    go(searchBack.href);
  }
</script>

<div class="column">
  <div class="head">
    <a href={searchBack.href} onclick={back} class="back focus" data-back><Icon name="back" />{searchBack.label}</a>
    <form role="search" class="field focus-within" onsubmit={submit}>
      <Icon name="search" />
      <input bind:this={input} bind:value={text} oninput={typing} onkeydown={keydown} type="search" id="search-q" aria-label="Search all mail" placeholder="Search all mail" autocomplete="off" enterkeyhint="search" />
      {#if text}<button type="button" class="clear press focus" aria-label="Clear the search" onclick={() => { text = ""; set({ q: "" }); input.focus(); }}><Icon name="close" /></button>{/if}
    </form>
    <div class="filters">
      <details class="menu-anchor" bind:this={fromMenu}>
        <summary class="chip press focus" class:on={!!s.from}><Icon name="down" /><span class="ellipsis">{s.from ? `From ${fromName}` : "From anyone"}</span></summary>
        <div class="menu card menu-start" role="menu" aria-label="From">
          <button type="button" role="menuitem" class="menu-item row-hover focus" onclick={() => pick(fromMenu, { from: "" })}>From anyone</button>
          {#if senders.length}<span class="menu-line" role="separator"></span>{/if}
          {#each senders as a (a.email)}
            <button type="button" role="menuitem" class="menu-item row-hover focus" onclick={() => pick(fromMenu, { from: a.email })}><span class="ellipsis">{a.name || a.email}</span></button>
          {/each}
          <span class="menu-note t-small muted" role="presentation">Or type from: and a name.</span>
        </div>
      </details>
      <button type="button" class="chip press focus" class:on={s.hasAttachment} aria-pressed={s.hasAttachment} onclick={() => set({ hasAttachment: !s.hasAttachment })}><Icon name="attach" />Has an attachment</button>
      <details class="menu-anchor" bind:this={inMenu}>
        <summary class="chip press focus" class:on={!!s.in}><Icon name="down" /><span class="ellipsis">{s.in ? `In ${inName}` : "Everywhere"}</span></summary>
        <div class="menu card menu-start" role="menu" aria-label="Where">
          <button type="button" role="menuitem" class="menu-item row-hover focus" onclick={() => pick(inMenu, { in: "" })}>Everywhere</button>
          <span class="menu-line" role="separator"></span>
          {#each places as p (p.key)}
            <button type="button" role="menuitem" class="menu-item row-hover focus" onclick={() => pick(inMenu, { in: p.key })}>{p.name}</button>
          {/each}
          {#if madeFolders.length}
            <span class="menu-line" role="separator"></span>
            <span class="menu-title t-small" role="presentation">Folders</span>
            {#each madeFolders as f (f.id)}
              <button type="button" role="menuitem" class="menu-item row-hover focus" onclick={() => pick(inMenu, { in: f.id })}><Icon name="folder" /><span class="ellipsis">{f.name}</span></button>
            {/each}
          {/if}
        </div>
      </details>
      <span class="hint t-small muted">or type <code class="mono">from:ruben</code>, <code class="mono">has:attachment</code>, <code class="mono">in:archive</code></span>
    </div>
  </div>

  {#if empty}
    <p class="t-small muted">Search looks in every stream, pile, Archive and Trash: subjects, text, attachment names and senders.</p>
  {:else if error}
    <States title="Search did not finish" text={error.status === 422 || error.status === 400 ? error.message : "Fluyo could not reach the mail server. Your mail is safe. Try again in a moment."} {error} onretry={() => tries++} />
  {:else if loading && !items.length}
    <section aria-busy="true" class="group">
      <h2 class="t-small muted" aria-live="polite">{slow ? "Still searching…" : "Searching all mail"}</h2>
      <Skeleton label="Searching all mail" />
    </section>
  {:else if !items.length}
    <States title={`Nothing found for “${typed || s.q}”`} text="Search looks in every stream, pile, Archive and Trash. Try fewer words, or only a name." action={clear?.label} href={clear?.href} />
  {:else}
    <section aria-labelledby="results-h" class="group" aria-busy={loading}>
      <h2 id="results-h" class="t-small muted" aria-live="polite">
        {#if slow}Still searching…{:else}{items.length === 1 ? "1 conversation" : `${items.length} conversations`}{shown ? ` with “${shown}”` : ""}, newest first{/if}
      </h2>
      <div class="card results">
        {#each items as m (m.id)}<SearchRow {m} {words} />{/each}
      </div>
      <p class="t-small muted">Search looks in every stream, pile, Archive and Trash: subjects, text, attachment names and senders.</p>
    </section>
  {/if}
</div>

<style>
  .column { gap: var(--space-6); }
  .head { display: flex; flex-direction: column; gap: var(--space-3); }
  .field {
    display: flex; align-items: center; gap: var(--space-2); min-height: var(--control-l); padding: 0 var(--space-2) 0 var(--space-4);
    border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); background: var(--surface); color: var(--ink-2);
  }
  .field input { flex: 1 1 auto; min-width: 0; min-height: var(--control-m); border: 0; background: transparent; color: var(--ink); font: inherit; outline: none; }
  .field input::-webkit-search-cancel-button { display: none; }
  .clear {
    display: flex; align-items: center; justify-content: center; width: var(--control-s); height: var(--control-s); padding: 0;
    border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: var(--ink-2); cursor: pointer;
  }
  .filters { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .chip {
    display: inline-flex; align-items: center; gap: var(--space-1); max-width: var(--picker-width); min-height: var(--control-s); padding: 0 var(--space-3);
    border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); background: var(--surface); color: var(--ink);
    font-size: var(--small-size); font-weight: var(--ui-weight); cursor: pointer; list-style: none;
  }
  .chip.on { background: var(--accent-tint); border-color: transparent; color: var(--accent-ink); }
  .group { display: flex; flex-direction: column; gap: var(--space-3); }
  .results { display: flex; flex-direction: column; overflow: hidden; }
</style>
