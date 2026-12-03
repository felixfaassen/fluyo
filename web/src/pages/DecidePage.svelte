<script lang="ts">
  import Avatar from "../components/Avatar.svelte";
  import Icon, { type IconName } from "../components/Icon.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { api, type ApiError, type Decision, type Message } from "../lib/api";
  import { fullTime, senderName } from "../lib/format";
  import { decideSender, go, handle, lists, load } from "../lib/state.svelte";
  import { domainOf, waiting } from "../lib/triage";

  // New senders, deciding on one sender (row 2 of the canvas): their first mail and the decision,
  // for this address or for anyone at its domain.
  let { addr }: { addr: string } = $props();

  const list = $derived(lists.newsenders);
  const senders = $derived(waiting(list.items));
  const w = $derived(senders.find((x) => x.addr === addr));
  const domain = $derived(domainOf(addr));
  const name = $derived(w ? senderName(w.first.from) : addr);
  const first = $derived(name.split(" ")[0]);
  // Opened from a link, New senders may not have loaded yet: wait for it before saying nobody waits.
  let fetched = $state(false);
  $effect(() => {
    if (list.loading || list.items.length) fetched = true;
  });

  let scope = $state<"address" | "domain">("address");
  let busy = $state(false);
  let msg = $state<Message | null>(null);
  let error = $state<ApiError | null>(null);

  async function fetchFirst(id: string) {
    error = null;
    try {
      msg = await api.read(id);
    } catch (err) {
      error = handle(err);
    }
  }
  const firstId = $derived(w?.first.id);
  $effect(() => {
    if (firstId && msg?.id !== firstId) fetchFirst(firstId);
  });

  const options: { d: Decision; icon: IconName; label: string; text: string }[] = [
    { d: "in", icon: "check", label: "Let in", text: "Their mail goes to your Inbox." },
    { d: "updates", icon: "updates", label: "Updates", text: "Read it when you like, as a stream with other newsletters." },
    { d: "receipts", icon: "receipts", label: "Receipts", text: "Kept and searchable, out of your way." },
    { d: "block", icon: "block", label: "Block", text: "You see nothing more from them. They get no notice." },
  ];

  async function choose(d: Decision) {
    if (busy) return;
    busy = true;
    const ok = scope === "domain"
      ? await decideSender(`@${domain}`, `anyone at ${domain}`, d)
      : await decideSender(addr, name, d);
    busy = false;
    if (ok) go("/stream/newsenders");
  }

  function back(e: MouseEvent) {
    e.preventDefault();
    go("/stream/newsenders");
  }
</script>

<div class="column column-decide">
  <a href="/stream/newsenders" onclick={back} class="back focus"><Icon name="back" />New senders · {senders.length} waiting</a>

  {#if list.error}
    <States title="New senders did not load" text="Fluyo could not reach the mail server. Your mail is safe. Try again in a moment." error={list.error} onretry={() => load("newsenders")} action="Back to Inbox" href="/" />
  {:else if !w}
    {#if list.loading || !fetched}
      <Skeleton variant="thread" label="Loading the sender" />
    {:else}
      <States title="Nobody waiting from this address" art="letter" text="This sender has a place already. Their mail goes where you decided." action="Back to New senders" href="/stream/newsenders" />
    {/if}
  {:else}
    <div class="split">
      <article class="message card" aria-labelledby="first-h">
        <div class="from">
          <Avatar person={name} size="xl" />
          <span class="who">
            <span class="t-body-strong">{name}</span>
            <span class="t-small muted ellipsis">{addr} · {fullTime(w.first.receivedAt, new Date())}</span>
          </span>
        </div>
        <h1 id="first-h" class="t-display-m">{w.first.subject || "(no subject)"}</h1>
        {#if error}
          <p class="muted">{w.first.preview}</p>
        {:else if !msg}
          <Skeleton label="Loading the message" />
        {:else}
          <div class="t-body-l text">{msg.text}</div>
        {/if}
      </article>

      <section class="decide" aria-labelledby="decide-h" aria-busy={busy || undefined}>
        <div class="ask">
          <h2 id="decide-h" class="t-display-s">Where does mail from {scope === "domain" ? domain : first} go?</h2>
          <p class="muted">You decide once. You can change it later from any of their messages.</p>
        </div>
        <fieldset class="scope">
          <legend class="section-title">Applies to</legend>
          <label class="choice"><input type="radio" name="scope" value="address" bind:group={scope} class="focus" />Only {addr}</label>
          <label class="choice"><input type="radio" name="scope" value="domain" bind:group={scope} class="focus" />Anyone at {domain}</label>
        </fieldset>
        <div class="options">
          {#each options as o (o.d)}
            <button type="button" class="option focus" class:lift={o.d !== "block"} class:press={o.d === "block"} class:primary={o.d === "in"} class:quiet={o.d === "block"} disabled={busy} onclick={() => choose(o.d)}>
              <Icon name={o.icon} class="icon-l" />
              <span class="option-text"><span class="t-body-strong">{o.label}</span><span class="t-small hint">{o.text}</span></span>
            </button>
          {/each}
        </div>
      </section>
    </div>
  {/if}
</div>

<style>
  .column-decide { max-width: var(--decide-max); gap: var(--space-7); }
  .split { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(var(--decide-col-min), 100%), 1fr)); gap: var(--space-8); align-items: start; }
  .message { padding: var(--space-7) var(--space-8) var(--space-8); display: flex; flex-direction: column; gap: var(--space-5); }
  .from { display: grid; grid-template-columns: var(--avatar-xl) minmax(0, 1fr); gap: var(--space-3); align-items: center; }
  .who { display: flex; flex-direction: column; min-width: 0; }
  .text { max-width: var(--measure-body); white-space: pre-wrap; overflow-wrap: anywhere; }
  .decide { display: flex; flex-direction: column; gap: var(--space-5); }
  .ask { display: flex; flex-direction: column; gap: var(--space-2); }
  .scope { margin: 0; padding: 0; border: 0; display: flex; flex-direction: column; gap: var(--space-1); }
  .scope legend { padding: 0 0 var(--space-1); }
  .choice { display: flex; align-items: center; gap: var(--space-3); min-height: var(--control-m); font-size: var(--ui-size); cursor: pointer; overflow-wrap: anywhere; }
  .choice input { margin: 0; accent-color: var(--accent); border: var(--hairline) solid transparent; }
  .options { display: flex; flex-direction: column; gap: var(--space-3); }
  .option {
    display: grid; grid-template-columns: var(--icon-l) minmax(0, 1fr); gap: var(--space-4); align-items: start;
    padding: var(--space-5) var(--space-6); border-radius: var(--radius-card); border: var(--hairline) solid var(--border);
    background: var(--surface); color: var(--ink); text-align: left; cursor: pointer;
  }
  .option[disabled] { opacity: .55; cursor: default; }
  .option-text { display: flex; flex-direction: column; gap: var(--space-1); }
  .hint { color: var(--muted); }
  .primary { background: var(--accent); border-color: var(--accent); color: var(--on-accent); }
  .primary .hint { color: var(--accent-tint); }
  .quiet { margin-top: var(--space-2); background: transparent; border-color: transparent; color: var(--ink-2); }
</style>
