<script lang="ts">
  import { api, type Answer, type Attendee, type CalEvent } from "../lib/api";
  import { answersLine, answerText, me, organises, whenText } from "../lib/calendar";
  import { announce, answered, go, handle, session, startWith } from "../lib/state.svelte";
  import Avatar from "./Avatar.svelte";
  import ConfirmDialog from "./ConfirmDialog.svelte";
  import Icon from "./Icon.svelte";

  // An event open beside the calendar (Calendar canvas row 1): what, when and where, Private, and everyone invited
  // with their answer. You answer an invitation here too; the organiser edits, writes to everyone or deletes.
  let { event, editable, owner, onclose, onedit, onchanged }: {
    event: CalEvent; editable: boolean; owner: string; onclose: () => void; onedit: () => void; onchanged: (e: CalEvent | null) => void;
  } = $props();

  const user = $derived(session.user);
  const mine = $derived(me(event, user));
  const organiser = $derived(organises(event, user));
  const canEdit = $derived(editable && organiser);
  const people = $derived(
    [...(event.attendees ?? [])].sort((a, b) => Number(!!b.organizer) - Number(!!a.organizer)),
  );
  const nameOf = (a: Attendee) => a.name || a.email;
  const orgName = $derived.by(() => {
    const o = event.attendees?.find((a) => a.organizer) ?? event.attendees?.find((a) => a.email.toLowerCase() === (event.organizer ?? "").toLowerCase());
    return o ? nameOf(o) : event.organizer || owner;
  });
  const whose = $derived(
    !event.attendees?.length ? (editable ? "Your calendar" : `${owner}’s calendar`)
    : organiser ? (orgName.toLowerCase() === user.toLowerCase() ? "You organise this" : `${orgName}, you organise this`)
    : `${orgName} organises this`,
  );
  const title = $derived(event.title || "Busy");

  let busy = $state(false);
  let asking = $state(false);

  async function answer(status: Answer) {
    busy = true;
    try {
      const before = organiser ? undefined : mine?.status;
      const e = await api.respond(event.id, status);
      answered(before, event.end);
      announce(`${answerText(status)}: your answer goes to ${orgName} by mail.`);
      onchanged(e);
    } catch (err) {
      handle(err);
      announce("Your answer was not sent. Try again in a moment.");
    } finally {
      busy = false;
    }
  }
  async function setPrivate(on: boolean) {
    busy = true;
    try {
      onchanged(await api.updateEvent(event.id, { private: on }));
      announce(on ? "Private: colleagues see Busy." : "Colleagues see the title again.");
    } catch (err) {
      handle(err);
      announce("Not changed. Try again in a moment.");
    } finally {
      busy = false;
    }
  }
  async function remove() {
    busy = true;
    try {
      await api.deleteEvent(event.id);
      asking = false;
      announce(event.attendees?.length ? "Deleted. Everyone invited gets a cancellation." : "Deleted.");
      onchanged(null);
    } catch (err) {
      handle(err);
      announce("Not deleted. Try again in a moment.");
    } finally {
      busy = false;
    }
  }
  function write() {
    startWith.to = people.filter((a) => a.email.toLowerCase() !== user.toLowerCase()).map((a) => ({ name: a.name, email: a.email }));
    startWith.subject = event.title;
    go("/compose");
  }
  const pill = (s: string) => (s === "accepted" ? "yes" : s === "tentative" ? "maybe" : s === "declined" ? "no" : "wait");
</script>

<aside aria-labelledby="ev-h" class="panel" data-testid="event-panel">
  <div class="tools">
    {#if canEdit}<button type="button" class="btn press focus" onclick={onedit}>Edit</button>{/if}
    {#if people.length > 1}<button type="button" class="btn press focus" onclick={write}>Write to everyone</button>{/if}
    <span class="grow"></span>
    {#if canEdit}<button type="button" class="icon-btn press focus" aria-label="Delete event" onclick={() => (asking = true)}><Icon name="trash" class="icon-m" /></button>{/if}
    <button type="button" class="icon-btn press focus" aria-label="Close" data-back onclick={onclose}><Icon name="close" class="icon-m" /></button>
  </div>
  <div class="head">
    <span class="t-small muted whose"><span class="swatch" aria-hidden="true"></span>{whose}</span>
    <h2 id="ev-h" class="t-display-m">{#if event.privacy === "private"}<Icon name="lock" class="icon-m" /><span class="sr">Private: </span>{/if}{title}</h2>
  </div>
  <ul class="facts">
    <li><Icon name="clock" class="icon-m" /><span>{whenText(event)}</span></li>
    {#if event.location}<li><Icon name="pin" class="icon-m" /><span>{event.location}</span></li>{/if}
    {#if event.description}<li><Icon name="text" class="icon-m" /><span class="ink-2 pre">{event.description}</span></li>{/if}
  </ul>
  {#if canEdit}
    <div class="private">
      <Icon name="lock" />
      <span class="col"><span class="t-ui strong" id="pv-l">Private</span><span class="t-small muted">Off: colleagues who have your calendar beside theirs see the title. On: they see only Busy.</span></span>
      <button type="button" role="switch" aria-checked={event.privacy === "private"} aria-labelledby="pv-l" class="switch focus" disabled={busy} onclick={() => setPrivate(event.privacy !== "private")}><span class="knob"></span></button>
    </div>
  {/if}
  {#if editable && mine && !organiser}
    <div class="answer">
      <span class="t-small label">Your answer</span>
      <div role="group" aria-label="Your answer" class="answers">
        {#each [["accepted", "Going"], ["tentative", "Maybe"], ["declined", "No"]] as [s, t] (s)}
          <button type="button" class="btn btn-l press focus grow-btn" class:on={mine.status === s} aria-pressed={mine.status === s} disabled={busy} onclick={() => answer(s as Answer)}>
            {#if mine.status === s}<Icon name="check" />{/if}{t}
          </button>
        {/each}
      </div>
    </div>
  {/if}
  {#if people.length}
    <section aria-labelledby="who-h" class="who">
      <div class="who-head"><h3 id="who-h" class="t-ui strong">{people.length === 1 ? "1 person" : `${people.length} people`}</h3><span class="t-small muted">{answersLine(people)}</span></div>
      <ul>
        {#each people as a (a.email)}
          <li data-testid="attendee">
            <Avatar person={nameOf(a)} size="m" self={a.email.toLowerCase() === user.toLowerCase()} />
            <span class="col"><span class="t-ui">{nameOf(a)}</span><span class="t-small muted ellipsis">{a.organizer ? "Organiser" : a.email}</span></span>
            <span class="pill t-caption {pill(a.status)}">{answerText(a.status)}</span>
          </li>
        {/each}
      </ul>
    </section>
    <p class="t-small muted">Answers come in by mail and show here.</p>
  {/if}
</aside>

{#if asking}
  <ConfirmDialog title={`Delete ${title}?`} text={event.attendees?.length ? "Everyone invited gets a cancellation by mail." : "It leaves your calendar."}
    confirm="Delete" busy={busy} onconfirm={remove} oncancel={() => (asking = false)} />
{/if}

<style>
  .panel {
    position: fixed; top: 0; right: 0; bottom: 0; z-index: 7; width: min(100%, calc(var(--picker-width) + var(--space-16) + var(--space-8)));
    display: flex; flex-direction: column; gap: var(--space-6); padding: var(--space-7) var(--space-8) var(--space-10);
    background: var(--surface); border-left: var(--hairline) solid var(--border); box-shadow: var(--shadow-dialog); overflow-y: auto;
  }
  .tools { display: flex; align-items: center; gap: var(--space-2); }
  .grow { flex: 1; }
  .icon-btn { display: flex; align-items: center; justify-content: center; width: var(--control-m); height: var(--control-m); padding: 0; border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: var(--ink-2); cursor: pointer; }
  .head { display: flex; flex-direction: column; gap: var(--space-1); }
  .head h2 { display: flex; align-items: center; gap: var(--space-2); }
  .whose { display: inline-flex; align-items: center; gap: var(--space-2); }
  .swatch { width: var(--space-2); height: var(--space-2); border-radius: var(--space-1); background: var(--accent-tint); }
  .facts { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: var(--space-3); }
  .facts li { display: flex; gap: var(--space-3); }
  .facts :global(svg) { color: var(--muted); }
  .ink-2 { color: var(--ink-2); }
  .pre { white-space: pre-wrap; }
  .private { display: flex; align-items: center; gap: var(--space-3); padding: var(--space-3) var(--space-4); border-radius: var(--radius-row); border: var(--hairline) solid var(--border-control); color: var(--ink-2); }
  .col { display: flex; flex-direction: column; flex: 1; min-width: 0; color: var(--ink); }
  .strong { font-weight: var(--body-strong-weight); }
  .switch {
    flex: none; width: calc(var(--control-l) + var(--space-1)); height: calc(var(--control-xs) - var(--space-1)); padding: calc(var(--space-1) - var(--hairline));
    border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); background: var(--surface-chip); display: flex; justify-content: flex-start; cursor: pointer;
  }
  .switch[aria-checked="true"] { justify-content: flex-end; background: var(--accent); border-color: var(--accent); }
  .knob { width: var(--space-5); height: var(--space-5); border-radius: 50%; background: var(--surface); box-shadow: var(--shadow-raised); }
  .answer { display: flex; flex-direction: column; gap: var(--space-2); }
  .label { color: var(--label); font-weight: var(--body-strong-weight); }
  .answers { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .grow-btn { flex: 1 1 0; }
  .btn.on { background: var(--accent-tint); border-color: var(--accent); color: var(--accent-ink); }
  .who { display: flex; flex-direction: column; gap: var(--space-2); }
  .who-head { display: flex; align-items: baseline; justify-content: space-between; gap: var(--space-3); }
  .who ul { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; }
  .who li { display: flex; align-items: center; gap: var(--space-3); min-height: calc(var(--control-l) + var(--space-2)); }
  .pill { display: inline-flex; align-items: center; min-height: var(--badge); padding: 0 var(--space-2); border-radius: var(--radius-pill); font-weight: var(--body-strong-weight); white-space: nowrap; }
  .yes { background: var(--avatar-green); color: var(--avatar-green-ink); }
  .maybe { background: var(--status-remind-bg); color: var(--status-remind-fg); }
  .no { background: var(--status-error-bg); color: var(--status-error-fg); }
  .wait { background: var(--surface-chip); color: var(--ink-2); }
</style>
