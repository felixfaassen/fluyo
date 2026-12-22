<script lang="ts">
  import { untrack } from "svelte";
  import ConfirmDialog from "../components/ConfirmDialog.svelte";
  import ConversationRow from "../components/ConversationRow.svelte";
  import AllKeys from "../components/AllKeys.svelte";
  import Icon from "../components/Icon.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { api } from "../lib/api";
  import { act, announce, folderList, folders, handle, lists, load, loadFolder } from "../lib/state.svelte";

  // Row 12 of the Mail canvas: the Archive and the trash, each conversation with Restore, the trash with
  // Empty trash behind a ConfirmDialog; and any folder made in a mail client, by its id.
  let { kind, id = "" }: { kind: "archive" | "trash" | "folder"; id?: string } = $props();
  const list = $derived(kind === "folder" ? folderList : lists[kind]);
  const copy = $derived(
    kind === "trash"
      ? { title: "Trash", intro: "Deleted conversations wait here until you empty the trash. Restore puts one back where it was.", section: "Deleted", foot: "Mail apps on your other devices show the same trash." }
      : kind === "archive"
        ? { title: "Archive", intro: "Conversations you archived, out of your streams. Search still finds them, and Restore puts one back in its stream.", section: "Archived", foot: "The newest show first." }
        : { title: folders.items.find((f) => f.id === id)?.name ?? "Folder", intro: "A folder you made in a mail app. Move to puts conversations here.", section: "Conversations", foot: "" },
  );

  // untrack: loading writes the list state this effect would otherwise rerun on.
  $effect(() => {
    const [k, i] = [kind, id];
    untrack(() => void (k === "folder" ? loadFolder(i) : load(k)));
  });

  let confirming = $state(false);
  let emptying = $state(false);
  async function empty() {
    emptying = true;
    try {
      const n = await api.emptyTrash();
      lists.trash.items = [];
      announce(`${n === 1 ? "1 message" : `${n} messages`} deleted for good.`);
    } catch (err) {
      const e = handle(err);
      announce(`Fluyo could not empty the trash. Try again in a moment.${e.requestId ? ` Request id ${e.requestId}.` : ""}`);
    } finally {
      emptying = false;
      confirming = false;
    }
    await load("trash");
  }
</script>

<div class="column">
  <header class="head">
    <div class="title">
      <h1 class="t-display-xl page-title">{copy.title}</h1>
      <p class="muted">{copy.intro}</p>
      <AllKeys />
    </div>
    {#if kind === "trash" && list.items.length}
      <button type="button" class="btn press focus" onclick={() => (confirming = true)}><Icon name="trash" />Empty trash</button>
    {/if}
  </header>

  {#if list.error}
    <States title={`${copy.title} did not load`} text="Fluyo could not reach the mail server. Your mail is safe. Try again in a moment." error={list.error} onretry={() => (kind === "folder" ? loadFolder(id) : load(kind))} action="Back to Inbox" href="/" />
  {:else if list.loading && !list.items.length}
    <section aria-busy="true" class="group">
      <h2 class="section-title">{copy.section}</h2>
      <Skeleton label={`Loading ${copy.title}`} />
    </section>
  {:else if !list.items.length}
    <States title={`Nothing in ${kind === "folder" ? copy.title : `the ${copy.title}`}`} art="letter" text={kind === "trash" ? "Conversations you delete wait here until you empty the trash." : kind === "archive" ? "Conversations you archive wait here, out of your streams." : "This folder is empty."} action="Back to Inbox" href="/" />
  {:else}
    <section aria-labelledby="list-h" class="group rows">
      <h2 id="list-h" class="section-title">{copy.section}</h2>
      {#each list.items as m (m.id)}
        <ConversationRow {m} stream={kind === "folder" ? undefined : kind} onrestore={kind === "folder" ? undefined : () => act("restore", [m])} />
      {/each}
    </section>
    {#if copy.foot}<p class="t-small muted">{copy.foot}</p>{/if}
  {/if}
</div>

{#if confirming}
  <ConfirmDialog
    title="Empty the trash?"
    text="Every conversation in it is deleted for good, in every mail app. Undo cannot bring them back."
    confirm={emptying ? "Emptying" : "Empty trash"}
    cancel="Keep them"
    busy={emptying}
    onconfirm={empty}
    oncancel={() => (confirming = false)}
  />
{/if}

<style>
  .head { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: var(--space-3) var(--space-6); }
  .title { display: flex; flex-direction: column; gap: var(--space-1); flex: 1 1 var(--header-text-basis); min-width: 0; }
  .title p { max-width: var(--measure-body); }
  .group { display: flex; flex-direction: column; }
  .rows { gap: var(--space-1); }
  .rows h2 { margin-bottom: var(--space-2); }
</style>
