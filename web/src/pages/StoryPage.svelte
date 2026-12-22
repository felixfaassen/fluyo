<script lang="ts">
  import Avatar from "../components/Avatar.svelte";
  import Icon from "../components/Icon.svelte";
  import MailArticle from "../components/MailArticle.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { api, type ApiError, type Story } from "../lib/api";
  import { fullTime } from "../lib/format";
  import { dayName, magazine, storyHref } from "../lib/stories";
  import { announce, go, handle, here, live, markSeen, stories as changed } from "../lib/state.svelte";

  // An opened story, row 16 of the Mail canvas: the story alone, read on the sender's site, the whole
  // mail one link away. j and k walk the magazine's stories, u goes back to it.
  let { id }: { id: string } = $props();

  const back = "/stream/updates?view=reading";
  const messageId = $derived(id.slice(0, id.lastIndexOf(".")));
  let stories = $state<Story[]>([]);
  let loading = $state(true);
  let error = $state<ApiError | null>(null);
  const now = new Date();

  const story = $derived(stories.find((s) => s.id === id));
  const others = $derived(stories.filter((s) => s.id !== id));
  const name = $derived(story ? story.sender.name || story.sender.email : "");
  const addr = $derived(story?.sender.email.toLowerCase() ?? "");

  async function load(m: string) {
    loading = true;
    error = null;
    try {
      if (!stories.some((s) => s.messageId === m)) stories = await api.messageStories(m);
    } catch (err) {
      error = handle(err);
    } finally {
      loading = false;
    }
  }
  $effect(() => void load(messageId));

  // Opening a story sees it; a newsletter whose every story was seen is read.
  $effect(() => {
    if (!story) return;
    magazine.seen.add(story.id);
    live.text = `${name}: ${story.title}`;
    if (story.unread && stories.every((s) => magazine.seen.has(s.id))) void read(story.messageId);
  });
  async function read(m: string) {
    try {
      await api.markRead([m]);
      for (const s of [...stories, ...magazine.items]) if (s.messageId === m) s.unread = false;
      markSeen(m);
    } catch (err) {
      handle(err);
    }
  }

  // j and k: the next and previous story of the magazine, or of this newsletter when it was opened on its own.
  function step(by: number) {
    const list = magazine.items.some((s) => s.id === id) ? magazine.items : stories;
    const next = list[list.findIndex((s) => s.id === id) + by];
    if (next) go(storyHref(next.id));
    else live.text = by > 0 ? "This is the last story." : "This is the first story.";
  }
  $effect(() => {
    here.reading = { j: () => step(1), k: () => step(-1), u: () => go(back) };
    return () => (here.reading = null);
  });

  function link(e: MouseEvent, href: string) {
    if (e.metaKey || e.ctrlKey || e.shiftKey) return;
    e.preventDefault();
    go(href);
  }

  async function hide() {
    const [a, n] = [addr, name];
    try {
      await api.hide(a);
      magazine.items = magazine.items.filter((s) => s.sender.email.toLowerCase() !== a);
      go(back);
      announce(`${n} is hidden from the reading view. Their updates stay in the list.`, () =>
        void api.hide(a, false).then(() => {
          changed.version++;
          announce(`${n} shows in the reading view again.`);
        }, handle));
    } catch (err) {
      const e = handle(err);
      announce(`Fluyo could not hide ${n}. Try again in a moment.${e.requestId ? ` Request id ${e.requestId}.` : ""}`);
    }
  }
</script>

<div class="story-page">
  <nav class="top">
    <a href={back} onclick={(e) => link(e, back)} class="back focus" data-back><Icon name="back" />Updates</a>
    <span class="keys t-small muted desktop-only" aria-hidden="true"><kbd class="key t-caption">k</kbd><kbd class="key t-caption">j</kbd>previous and next story<span>·</span><kbd class="key t-caption">u</kbd>back</span>
  </nav>

  {#if error}
    <States title="This story did not load" text="Fluyo could not reach the mail server. Your mail is safe. Try again in a moment." {error} onretry={() => load(messageId)} action="Back to Updates" href={back} />
  {:else if loading && !story}
    <Skeleton variant="thread" label="Loading the story" />
  {:else if !story}
    <States title="This story is gone" text="Its newsletter left Updates, or its sender is hidden here. Search still finds the mail." action="Back to Updates" href={back} />
  {:else}
    <article class="body" aria-labelledby="story-title">
      <header class="head">
        <h1 id="story-title" class="t-display-l page-title">{story.title}</h1>
        <p class="by t-small">
          <Avatar person={name} size="xs" /><span class="t-body-strong">{name}</span><span aria-hidden="true">·</span><span class="muted">{fullTime(story.receivedAt, now)}</span>
          {#if !story.whole && !story.plain && story.subject && story.subject !== story.title}<span aria-hidden="true">·</span><span class="muted">from “{story.subject}”</span>{/if}
        </p>
      </header>

      {#if story.whole}
        <p class="note t-small">Fluyo found no separate stories in this newsletter, so it shows as {name} sent it.</p>
        <MailArticle id={story.messageId} sender={addr} {name}>
          {#snippet fallback()}
            <!-- eslint-disable-next-line svelte/no-at-html-tags -- the server's split keeps only safe tags and checked links -->
            <div class="text t-body-l">{@html story.text ?? ""}</div>
          {/snippet}
        </MailArticle>
      {:else}
        {#if story.picture}<img class="picture" src={story.picture} alt="" referrerpolicy="no-referrer" />{/if}
        {#if story.images === "blocked" && !story.picture}
          <p class="note t-small" data-testid="pictures-blocked">Pictures from {name} are not loaded. <button type="button" class="link focus" onclick={() => api.showImages(addr).then(() => ((stories = []), load(messageId)), handle)}>Show pictures from {name}</button></p>
        {/if}
        <!-- eslint-disable-next-line svelte/no-at-html-tags -- the server's split keeps only safe tags and checked links -->
        <div class="text" class:plain={story.plain} data-testid="story-text">{@html story.text ?? ""}</div>
      {/if}

      <footer class="actions">
        {#if story.link}
          <a href={story.link} target="_blank" rel="noopener noreferrer" class="btn btn-l btn-primary press focus">Read on {story.site}<Icon name="external" /></a>
        {/if}
        <a href={`/message/${encodeURIComponent(story.messageId)}?from=reading`} onclick={(e) => link(e, `/message/${encodeURIComponent(story.messageId)}?from=reading`)} class="original focus">See the original mail</a>
        <button type="button" class="btn btn-s btn-ghost press focus hide" onclick={hide}><Icon name="block" />Hide {name} here</button>
      </footer>
    </article>

    {#if others.length}
      <section aria-label="More from this newsletter" class="more">
        <h2 class="section-title">More from this newsletter</h2>
        <div class="grid">
          {#each others as s (s.id)}
            <a href={storyHref(s.id)} onclick={(e) => link(e, storyHref(s.id))} class="other focus" class:card={!s.picture}>
              {#if s.picture}<img src={s.picture} alt="" loading="lazy" referrerpolicy="no-referrer" />{/if}
              <span class="t-display-s title">{s.title}</span>
              {#if s.lead}<span class="t-body ink-2 clip">{s.lead}</span>{/if}
              <span class="t-small meta">{#if s.unread}<span class="dot" aria-label="unread"></span>{/if}<span class="ink-2">{name}</span>·<span class="muted">{dayName(s.receivedAt, now)}</span></span>
            </a>
          {/each}
        </div>
      </section>
    {/if}
  {/if}
</div>

<style>
  .story-page { display: flex; flex-direction: column; gap: var(--space-8); width: 100%; max-width: var(--thread-max); margin: 0 auto; }
  .top { display: flex; align-items: center; justify-content: space-between; gap: var(--space-4); }
  .back { display: inline-flex; align-items: center; gap: var(--space-1); color: var(--ink); text-decoration: none; font-weight: var(--ui-weight); }
  .keys { display: inline-flex; align-items: center; gap: var(--space-2); }
  .key { border-radius: var(--radius-pill); }
  .body { display: flex; flex-direction: column; gap: var(--space-6); }
  .head { display: flex; flex-direction: column; gap: var(--space-3); }
  .page-title { margin: 0; overflow-wrap: anywhere; }
  .by { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); margin: 0; color: var(--ink-2); }
  .picture { display: block; width: 100%; max-height: calc(var(--measure-text) * 0.6); object-fit: cover; border-radius: var(--radius-card); }
  .note { margin: 0; padding: var(--space-3) var(--space-5); border-radius: var(--radius-card); background: var(--surface-chip); color: var(--ink-2); }
  .text { max-width: var(--measure-body); color: var(--ink-2); overflow-wrap: anywhere; }
  .text :global(p) { margin: 0 0 var(--space-4); font-size: var(--body-l-size); line-height: var(--body-l-line); }
  .text:not(.plain) :global(p:first-child) { color: var(--ink); font-size: var(--display-s-size); line-height: var(--display-s-line); font-weight: var(--body-weight); }
  .text :global(h3) { margin: var(--space-6) 0 var(--space-3); color: var(--ink); font-size: var(--display-s-size); line-height: var(--display-s-line); }
  .text :global(a) { color: var(--accent); }
  .text :global(table) { border-collapse: collapse; margin: 0 0 var(--space-4); }
  .text :global(td) { padding: var(--space-1) var(--space-4) var(--space-1) 0; border-bottom: var(--hairline) solid var(--divider); }
  .actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3) var(--space-5); padding-top: var(--space-6); border-top: var(--hairline) solid var(--divider); }
  .original { color: var(--accent); font-weight: var(--ui-weight); }
  .hide { margin-left: auto; }
  .link { padding: 0; border: 0; background: none; color: var(--accent); font: inherit; font-weight: var(--ui-weight); cursor: pointer; }
  .more { display: flex; flex-direction: column; gap: var(--space-5); }
  .section-title { display: flex; align-items: center; gap: var(--space-4); }
  .section-title::after { content: ""; flex: 1; border-top: var(--hairline) solid var(--divider); }
  .grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--space-6); align-items: start; }
  .other { display: flex; flex-direction: column; gap: var(--space-2); color: inherit; text-decoration: none; border-radius: var(--radius-card); }
  .other img { display: block; width: 100%; aspect-ratio: 3 / 2; object-fit: cover; border-radius: var(--radius-card); margin-bottom: var(--space-2); }
  .other.card { padding: var(--space-5) var(--space-6); background: var(--surface); }
  /* Hover as on the magazine cards: the title turns accent and the picture dims. */
  .other { cursor: pointer; }
  .other img, .other .title { transition: opacity var(--duration-fast) var(--ease-out), color var(--duration-fast) var(--ease-out); }
  @media (hover: hover) {
    .other:hover .title { color: var(--accent-hover); }
    .other:hover img { opacity: .85; }
    .other.card:hover { background: var(--surface-chip); }
  }
  @media (prefers-reduced-motion: reduce) { .other img, .other .title { transition: none; } }
  .ink-2 { color: var(--ink-2); }
  .clip { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; }
  .meta { display: inline-flex; align-items: center; gap: var(--space-2); }
  .dot { flex: none; width: var(--dot); height: var(--dot); border-radius: 50%; background: var(--accent); }
</style>
