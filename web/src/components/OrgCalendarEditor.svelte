<script lang="ts">
  import { untrack } from "svelte";
  import Icon from "./Icon.svelte";
  import { api, type ApiError, type OrgCalendar } from "../lib/api";
  import { announce } from "../lib/state.svelte";

  // Admin › Calendar (Calendar canvas row 6, docs/architecture.md "Calendars for everyone"): what colleagues
  // see of each other's default calendar, the calendars the admins share with everyone, and the rooms.
  // Each person's calendar follows the choice at their next visit to the web app; the counts say how
  // far that has got. Rooms are made in the mail server, so they show without a switch.
  // A chunk of its own: only the Admin page loads it.
  let org = $state<OrgCalendar | null>(null);
  let loadError = $state<ApiError | null>(null);
  let saveError = $state("");
  let adding = $state(false), name = $state(""), busy = $state(false);

  function load() {
    loadError = null;
    api.orgCalendar().then((o) => (org = o), (e) => (loadError = e));
  }
  $effect(() => untrack(load));

  async function setColleagues(c: OrgCalendar["colleagues"]) {
    if (!org || org.colleagues === c) return;
    saveError = "";
    try {
      org = await api.setOrgCalendar(c);
      announce(c === "details"
        ? "Colleagues see each other's titles, times and places, from each person's next visit."
        : "Colleagues see only when each other is busy, from each person's next visit.");
    } catch (e) {
      saveError = (e as ApiError).message;
      org = await api.orgCalendar().catch(() => org);
    }
  }

  async function toggle(id: string) {
    const c = org?.calendars?.find((x) => x.id === id);
    if (!c) return;
    saveError = "";
    try {
      const next = await api.setSharedCalendar(id, !c.shared);
      c.shared = next.shared;
      announce(next.shared ? `Everyone sees ${next.name}.` : `Only the admins see ${next.name}.`);
    } catch (e) {
      saveError = (e as ApiError).message;
    }
  }

  async function create(ev: SubmitEvent) {
    ev.preventDefault();
    if (!org || !name.trim() || busy) return;
    busy = true;
    saveError = "";
    try {
      const c = await api.createSharedCalendar(name.trim());
      org.calendars = [...(org.calendars ?? []), c];
      announce(`${c.name} is shared with everyone. Add its events in Calendar.`);
      adding = false;
      name = "";
    } catch (e) {
      saveError = (e as ApiError).message;
    } finally {
      busy = false;
    }
  }
  const people = (n: number) => (n === 1 ? "1 person" : `${n} people`);
</script>

<section id="adm-cal" aria-labelledby="adm-cal-h" class="card section" data-testid="org-calendar">
  <div class="section-head">
    <span class="mark" aria-hidden="true"><Icon name="calendar" /></span>
    <span class="section-text"><h2 id="adm-cal-h" class="t-display-s strong">Calendar</h2><span class="muted t-small">What colleagues see of each other’s calendars, and the calendars everyone shares.</span></span>
  </div>
  {#if loadError?.status === 409}
    <p class="muted t-small" data-testid="org-calendar-off">These settings need the groups the install makes. Run <code>fluyo upgrade</code> to add them.</p>
  {:else if loadError}
    <p class="error t-small">The calendar settings did not load. {loadError.message} <button type="button" class="link focus" onclick={load}>Try again</button></p>
  {:else if !org}
    <p class="muted t-small">Loading the calendar settings…</p>
  {:else}
    <div class="grid">
      <fieldset class="choices">
        <legend class="label t-small">What colleagues see by default</legend>
        <label class="choice" class:on={org.colleagues === "details"}>
          <input type="radio" name="colleagues" value="details" checked={org.colleagues === "details"} onchange={() => setColleagues("details")} class="focus" data-testid="colleagues-details" />
          <span class="row-text"><span class="t-ui">Titles, times and places</span><span class="ink-2 t-small">A colleague sees “Draft report review, Room Maas”.</span></span>
        </label>
        <label class="choice" class:on={org.colleagues === "busy"}>
          <input type="radio" name="colleagues" value="busy" checked={org.colleagues === "busy"} onchange={() => setColleagues("busy")} class="focus" data-testid="colleagues-busy" />
          <span class="row-text"><span class="t-ui">Only free and busy</span><span class="ink-2 t-small">A colleague sees “Busy” from 10:00 to 11:00.</span></span>
        </label>
        <span class="muted t-small">Anyone can still mark one event private. Each person’s calendar follows this choice at their next visit to Fluyo.</span>
        <span class="muted t-small" data-testid="org-calendar-counts">
          {people(org.applied)} {org.applied === 1 ? "has" : "have"} this setting now.
          {#if org.atLimit}{people(org.atLimit)} already {org.atLimit === 1 ? "shares" : "share"} their calendar with as many people as the mail server allows, so colleagues see only when they are busy.{/if}
        </span>
      </fieldset>
      <div class="rows">
        <span class="label t-small list-head">Calendars shared with everyone</span>
        {#each org.calendars ?? [] as c (c.id)}
          <div class="switch-row">
            <span class="row-text"><span class="t-ui">{c.name}</span><span class="muted t-small">{c.shared ? "Everyone sees it; the admins add its events" : "Off: only the admins see it"}</span></span>
            <button type="button" role="switch" aria-checked={c.shared} aria-label={c.name} class="switch press focus" class:checked={c.shared} onclick={() => toggle(c.id)} data-testid="shared-calendar"><span class="knob"></span></button>
          </div>
        {/each}
        {#each org.rooms ?? [] as r (r.id)}
          <div class="switch-row" data-testid="room">
            <span class="row-text"><span class="t-ui">{r.name}</span><span class="muted t-small">Bookable by everyone · {r.email}</span></span>
          </div>
        {/each}
        {#if !org.calendars?.length && !org.rooms?.length}
          <p class="muted t-small empty">No shared calendars or rooms yet. Rooms are added in the mail server’s admin.</p>
        {/if}
        {#if adding}
          <form class="add" onsubmit={create}>
            <label class="field"><span class="label t-small">Name</span>
              <!-- svelte-ignore a11y_autofocus -->
              <input bind:value={name} class="input focus" maxlength="255" placeholder="Office closures" autofocus data-testid="shared-calendar-name" /></label>
            <span class="actions">
              <button type="submit" class="btn btn-primary press focus" disabled={!name.trim() || busy}>Share with everyone</button>
              <button type="button" class="btn btn-ghost press focus" onclick={() => { adding = false; name = ""; }}>Cancel</button>
            </span>
          </form>
        {:else}
          <span class="new"><button type="button" class="btn press focus" onclick={() => (adding = true)} data-testid="new-shared-calendar"><Icon name="plus" />New shared calendar</button></span>
        {/if}
      </div>
    </div>
    {#if saveError}<p class="error t-small" role="alert">Not saved. {saveError}</p>{/if}
  {/if}
</section>

<style>
  .section { padding: var(--space-6) var(--space-7); display: flex; flex-direction: column; gap: var(--space-5); scroll-margin-top: var(--space-6); }
  .section-head { display: flex; gap: var(--space-3); align-items: flex-start; }
  .section-text { display: flex; flex-direction: column; gap: var(--space-1); }
  .mark { width: var(--control-m); height: var(--control-m); flex: none; border-radius: var(--radius-input); display: flex; align-items: center; justify-content: center; background: var(--accent-tint); color: var(--accent-ink); }
  .strong { margin: 0; font-weight: var(--ui-weight); }
  .grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(var(--decide-col-min), 100%), 1fr)); gap: var(--space-5) var(--space-7); align-items: start; }
  .choices { margin: 0; padding: 0; border: 0; display: flex; flex-direction: column; gap: var(--space-2); min-width: 0; }
  .choices legend { padding: 0; margin-bottom: var(--space-2); }
  .choice { display: flex; gap: var(--space-3); align-items: flex-start; padding: var(--space-3) var(--space-4); border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); cursor: pointer; }
  .choice.on { border-color: var(--accent); background: var(--accent-tint); }
  .choice input { margin: var(--space-1) 0 0; accent-color: var(--accent); }
  .ink-2 { color: var(--ink-2); }
  .rows { display: flex; flex-direction: column; min-width: 0; }
  .list-head { margin-bottom: var(--space-1); }
  .label { font-weight: var(--ui-weight); color: var(--label); }
  .switch-row { display: flex; align-items: center; gap: var(--space-3); min-height: var(--space-14); padding: var(--space-3) 0; box-sizing: border-box; border-bottom: var(--hairline) solid var(--divider); }
  .row-text { display: flex; flex-direction: column; flex: 1; min-width: 0; overflow-wrap: anywhere; }
  .switch { flex: none; width: var(--tab-pill-w); height: var(--tab-pill-h); padding: calc(var(--hairline) * 3); box-sizing: border-box; display: flex; justify-content: flex-start; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); background: var(--surface-chip); cursor: pointer; }
  .switch.checked { justify-content: flex-end; border-color: var(--accent); background: var(--accent); }
  .knob { width: var(--space-5); height: var(--space-5); border-radius: 50%; background: var(--surface); box-shadow: var(--shadow-raised); }
  .checked .knob { background: var(--on-accent); }
  .new { padding-top: var(--space-3); }
  .empty { margin: 0; padding: var(--space-3) 0; }
  .add { display: flex; flex-direction: column; gap: var(--space-3); padding-top: var(--space-3); }
  .field { display: flex; flex-direction: column; gap: var(--space-2); min-width: 0; }
  .input { min-height: var(--control-l); padding: 0 var(--space-3); box-sizing: border-box; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); background: var(--surface); font: inherit; font-size: var(--body-size); color: var(--ink); width: 100%; }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .link { padding: 0; border: 0; background: transparent; color: var(--accent); font: inherit; cursor: pointer; }
  .error { margin: 0; color: var(--status-error-fg); }
  p { margin: 0; }
</style>
