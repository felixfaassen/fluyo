<script lang="ts">
  import { modal } from "../lib/modal";
  import { untrack } from "svelte";
  import { api, type Address, type CalEvent, type EventChange, type NewEvent } from "../lib/api";
  import { at, clock, dateValue, zone } from "../lib/calendar";
  import { announce, go, handle, session } from "../lib/state.svelte";
  import AddressField from "./AddressField.svelte";
  import Icon from "./Icon.svelte";

  // New event and Edit, row 2 of the Calendar canvas: the title, the day and times, the people with whether
  // they are all free then, where, a description and Private. With people it sends invitations;
  // a new time on an event asks everyone again. Repeat, rooms and the video call come later.
  let { event = null, start, end, people: given = [], calendarName, onclose, onsaved }: {
    event?: CalEvent | null; start: Date; end: Date; people?: Address[]; calendarName: string;
    onclose: () => void; onsaved: (e: CalEvent) => void;
  } = $props();

  const editing = untrack(() => !!event);
  const was = untrack(() => event);
  const others = (e: CalEvent | null) => (e?.attendees ?? []).filter((a) => a.email.toLowerCase() !== session.user.toLowerCase() && !a.organizer).map((a) => ({ name: a.name, email: a.email }));

  let title = $state(untrack(() => event?.title ?? ""));
  let day = $state(untrack(() => dateValue(event ? new Date(event.start) : start)));
  let from = $state(untrack(() => clock(event ? new Date(event.start) : start)));
  let to = $state(untrack(() => clock(event ? new Date(event.end) : end)));
  let list = $state<Address[]>(untrack(() => (event ? others(event) : given)));
  let bad = $state<string[]>([]);
  let typed = $state("");
  let where = $state(untrack(() => event?.location ?? ""));
  let note = $state(untrack(() => event?.description ?? ""));
  let priv = $state(untrack(() => event?.privacy === "private"));
  let known = $state<Address[]>([]);
  let saving = $state(false);
  let problem = $state("");
  let field = $state<AddressField>();
  let titleInput = $state<HTMLInputElement>();

  const s = $derived(at(day, from));
  const e = $derived(at(day, to));
  const valid = $derived(!!s && !!e && e > s);

  $effect(() => {
    titleInput?.focus();
    api.composeInfo().then((i) => (known = i.people ?? []), handle);
  });

  // Whether everyone is free at the chosen time: find-free-time over exactly that period.
  let free = $state<"yes" | "no" | "">("");
  $effect(() => {
    const emails = list.map((a) => a.email);
    const [a, b] = [s, e];
    free = "";
    if (!emails.length || !a || !b || b <= a) return;
    const ctrl = new AbortController();
    const t = setTimeout(() => {
      const minutes = Math.round((b.getTime() - a.getTime()) / 60_000);
      api.freeTime({ people: emails, after: a, before: b, minutes, timeZone: zone() }, ctrl.signal).then(
        (f) => (free = (f.slots ?? []).some((p) => new Date(p.start) <= a && new Date(p.end) >= b) ? "yes" : "no"),
        () => (free = ""), // a colleague outside the instance has no free time to show: say nothing
      );
    }, 400);
    return () => {
      clearTimeout(t);
      ctrl.abort();
    };
  });

  const words = ["", "", "both", "all three", "all four", "all five", "all six", "all seven", "all eight", "all nine", "all ten"];
  const everyone = $derived(words[list.length + 1] ?? `all ${list.length + 1}`);
  const planHref = $derived(`/calendar/plan?${new URLSearchParams({ with: list.map((a) => a.email).join(","), title, day })}`);

  async function save() {
    field?.commit();
    if (bad.length) return void (problem = `“${bad[0]}” is not a mail address. Correct it or remove it.`);
    if (!title.trim()) return void (problem = "Give the event a title.");
    if (!s || !e) return void (problem = "Fill in the day and both times.");
    if (e <= s) return void (problem = "The end comes before the start. Change one of the times.");
    problem = "";
    saving = true;
    try {
      let saved: CalEvent;
      if (was) {
        const c: EventChange = {};
        if (title.trim() !== was.title) c.title = title.trim();
        if (s.getTime() !== new Date(was.start).getTime() || e.getTime() !== new Date(was.end).getTime()) Object.assign(c, { start: s.toISOString(), end: e.toISOString(), timeZone: zone() });
        if (where.trim() !== (was.location ?? "")) c.location = where.trim();
        if (note.trim() !== (was.description ?? "")) c.description = note.trim();
        if (priv !== (was.privacy === "private")) c.private = priv;
        const before = others(was).map((a) => a.email.toLowerCase());
        const now = list.map((a) => a.email.toLowerCase());
        const add = list.filter((a) => !before.includes(a.email.toLowerCase()));
        const remove = before.filter((x) => !now.includes(x));
        if (add.length) c.addAttendees = add;
        if (remove.length) c.removeAttendees = remove;
        saved = Object.keys(c).length ? await api.updateEvent(was.id, c) : was;
        announce(c.start && was.attendees?.length ? "Moved. Everyone is asked again." : "Saved.");
      } else {
        const n: NewEvent = { title: title.trim(), start: s.toISOString(), end: e.toISOString(), timeZone: zone() };
        if (where.trim()) n.location = where.trim();
        if (note.trim()) n.description = note.trim();
        if (priv) n.private = true;
        if (list.length) n.attendees = list;
        saved = await api.createEvent(n);
        announce(list.length ? `Sent. ${list.length === 1 ? "The invitation goes" : "Invitations go"} out by mail.` : "Added to your calendar.");
      }
      onsaved(saved);
    } catch (err) {
      const x = handle(err);
      problem = x.status === 400 || x.status === 422 ? `Not saved: ${x.message}` : "Not saved. Fluyo could not reach the calendar; try again in a moment.";
    } finally {
      saving = false;
    }
  }

  function key(ev: KeyboardEvent) {
    if (ev.key === "Escape") {
      ev.preventDefault();
      onclose();
    } else if (ev.key === "Enter" && (ev.metaKey || ev.ctrlKey)) {
      ev.preventDefault();
      void save();
    }
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="scrim" onclick={(ev) => ev.target === ev.currentTarget && onclose()} onkeydown={key}>
  <div role="dialog" aria-modal="true" use:modal aria-labelledby="ev-dialog-h" class="dialog pop-in" data-testid="event-dialog">
  <form class="form" onsubmit={(ev) => { ev.preventDefault(); void save(); }}>
    <div class="top">
      <h2 id="ev-dialog-h" class="t-ui muted strong">{editing ? "Edit event" : "New event"}</h2>
      <button type="button" class="icon-btn press focus" aria-label="Close" onclick={onclose}><Icon name="close" class="icon-m" /></button>
    </div>
    <label for="ev-title" class="sr">Title</label>
    <input id="ev-title" bind:this={titleInput} bind:value={title} class="title t-display-m focus" placeholder="Title" autocomplete="off" />
    <div class="rows">
      <span class="ic"><Icon name="clock" class="icon-m" /></span>
      <div class="line">
        <label for="ev-day" class="sr">Day</label><input id="ev-day" type="date" bind:value={day} class="input focus" />
        <label for="ev-from" class="sr">From</label><input id="ev-from" type="time" bind:value={from} class="input time focus" />
        <span class="muted">to</span>
        <label for="ev-to" class="sr">To</label><input id="ev-to" type="time" bind:value={to} class="input time focus" />
      </div>

      <span class="ic"><Icon name="contacts" class="icon-m" /></span>
      <div class="people">
        <AddressField bind:this={field} id="ev-people" label="People" bind:list bind:bad bind:typed people={known} taken={list} placeholder="Add people" />
      </div>

      {#if list.length && free}
        <span></span>
        <div class="free t-small" class:busy={free === "no"} data-testid="free-line">
          <span class="strong">{#if free === "yes"}<Icon name="check" />Free for {everyone}{:else}<Icon name="alert" />Not everyone is free then{/if}</span>
          <a href={planHref} onclick={(ev) => { ev.preventDefault(); onclose(); go(planHref); }}>See their days side by side</a>
        </div>
      {/if}

      <span class="ic"><Icon name="pin" class="icon-m" /></span>
      <div><label for="ev-where" class="sr">Where</label><input id="ev-where" bind:value={where} class="input wide focus" placeholder="Where" autocomplete="off" /></div>

      <span class="ic"><Icon name="text" class="icon-m" /></span>
      <div><label for="ev-note" class="sr">Description</label><textarea id="ev-note" bind:value={note} rows="2" class="input wide area focus" placeholder="Description"></textarea></div>

      <span class="ic"><Icon name="lock" class="icon-m" /></span>
      <div class="switch-line">
        <span class="col"><span class="t-ui strong-ish" id="ev-priv-l">Private</span><span class="t-small muted">Colleagues who see your calendar see only Busy.</span></span>
        <button type="button" role="switch" aria-checked={priv} aria-labelledby="ev-priv-l" class="switch focus" onclick={() => (priv = !priv)}><span class="knob"></span></button>
      </div>
    </div>
    {#if problem}<p class="problem t-small" role="alert">{problem}</p>{/if}
    <div class="foot">
      <span class="t-small muted note">Goes to your calendar, {calendarName}</span>
      <button type="button" class="btn btn-l press focus" onclick={onclose}>Cancel</button>
      <button type="submit" class="btn btn-primary btn-l press focus" disabled={saving || !valid}>
        <Icon name="check" />{editing ? "Save changes" : list.length ? "Send invitations" : "Add to calendar"}
      </button>
    </div>
  </form>
  </div>
</div>

<style>
  .scrim { position: fixed; inset: 0; z-index: 8; display: flex; align-items: flex-start; justify-content: center; padding: var(--space-16) var(--space-4); background: var(--scrim); overflow-y: auto; }
  .dialog {
    width: 100%; max-width: calc(var(--content-max) - var(--space-16) * 3.75); display: flex; flex-direction: column; gap: var(--space-5);
    padding: var(--space-7) var(--space-8); border-radius: var(--radius-card); background: var(--surface); box-shadow: var(--shadow-dialog);
  }
  .form { display: flex; flex-direction: column; gap: var(--space-5); }
  .top { display: flex; align-items: center; justify-content: space-between; gap: var(--space-3); }
  .strong { font-weight: var(--body-strong-weight); display: inline-flex; align-items: center; gap: var(--space-2); }
  .strong-ish { font-weight: var(--ui-weight); }
  .icon-btn { display: flex; align-items: center; justify-content: center; width: var(--control-l); height: var(--control-l); padding: 0; border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: var(--ink); cursor: pointer; }
  .title { width: 100%; padding: 0 0 var(--space-2); border: 0; border-bottom: var(--hairline) solid var(--border-control); background: transparent; color: var(--ink); outline: none; font-family: var(--font-display); }
  .rows { display: grid; grid-template-columns: var(--icon-l) minmax(0, 1fr); gap: var(--space-4) var(--space-3); align-items: center; }
  .ic { display: flex; color: var(--muted); }
  .line { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .input {
    min-height: var(--control-l); padding: 0 var(--space-3); border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input);
    background: var(--surface); color: var(--ink); font: inherit; outline: none; color-scheme: light dark;
  }
  .time { font-variant-numeric: tabular-nums; }
  .wide { width: 100%; }
  .area { padding: var(--space-2) var(--space-3); resize: vertical; line-height: var(--body-line); }
  .people :global(.field) { border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); padding: var(--space-1) var(--space-3); }
  .free { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-4); padding: var(--space-2) var(--space-4); border-radius: var(--radius-row); background: var(--avatar-green); color: var(--avatar-green-ink); }
  .free.busy { background: var(--status-remind-bg); color: var(--status-remind-fg); }
  .free a { margin-left: auto; color: inherit; font-weight: var(--ui-weight); }
  .switch-line { display: flex; align-items: center; gap: var(--space-3); }
  .col { display: flex; flex-direction: column; flex: 1; }
  .switch {
    flex: none; width: calc(var(--control-l) + var(--space-1)); height: calc(var(--control-xs) - var(--space-1)); padding: calc(var(--space-1) - var(--hairline));
    border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); background: var(--surface-chip); display: flex; justify-content: flex-start; cursor: pointer;
  }
  .switch[aria-checked="true"] { justify-content: flex-end; background: var(--accent); border-color: var(--accent); }
  .knob { width: var(--space-5); height: var(--space-5); border-radius: 50%; background: var(--surface); box-shadow: var(--shadow-raised); }
  .problem { padding: var(--space-2) var(--space-4); border-radius: var(--radius-row); background: var(--status-error-bg); color: var(--status-error-fg); }
  .foot { display: flex; flex-wrap: wrap; align-items: center; justify-content: flex-end; gap: var(--space-2); padding-top: var(--space-4); border-top: var(--hairline) solid var(--divider); }
  .note { margin-right: auto; }
</style>
