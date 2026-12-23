<script lang="ts">
  import { modal } from "../lib/modal";
  import { untrack } from "svelte";
  import type { ApiError } from "../lib/api";
  import { drive, groupName, href, keepFor, People, type FileLock, type GroupLink, type Handed, type Retention, type TopFolder } from "../lib/drive";
  import { announce, nav, session } from "../lib/state.svelte";
  import ConfirmDialog from "./ConfirmDialog.svelte";
  import Icon from "./Icon.svelte";

  // Drive canvas row 5, the drive on the Admin page: the top-level folders and the group that opens
  // each, whether links outside are allowed from it, the folders of people who left, how long versions
  // stay, and the locks, with Break the lock for one that is stuck.
  let folders = $state<TopFolder[] | null>(null);
  let locks = $state<FileLock[]>([]);
  let leavers = $state<Handed[]>([]);
  let error = $state<ApiError | null>(null);
  let off = $state(false);

  function load() {
    error = null;
    drive.folders().then((f) => (folders = f), (e: ApiError) => (e.status === 501 ? (off = true) : (error = e)));
    drive.locks().then((l) => (locks = l), () => {});
    drive.leavers().then((l) => (leavers = l), () => {});
    drive.retention().then((r) => (rule = r), () => {});
  }
  $effect(() => untrack(load));

  // New top-level folder and Edit: a name, the groups that open it, and links outside.
  let editing = $state<{ name: string; fresh: boolean; groups: GroupLink[]; links: boolean; add: string; access: "read" | "write" } | null>(null);
  let saveError = $state("");
  let saving = $state(false);
  function edit(f?: TopFolder) {
    saveError = "";
    editing = f
      ? { name: f.name, fresh: false, groups: f.groups.map((g) => ({ ...g })), links: f.links, add: "", access: "write" }
      : { name: "", fresh: true, groups: [], links: false, add: "", access: "write" };
  }
  async function save() {
    if (!editing) return;
    const e = editing;
    const groups = [...e.groups];
    if (e.add.trim()) groups.push({ group: e.add.trim(), access: e.access });
    if (!e.name.trim()) return void (saveError = "A folder needs a name.");
    saving = true;
    saveError = "";
    try {
      await drive.putFolder(e.name.trim(), groups, e.links);
      editing = null;
      announce(e.fresh ? `Made the folder ${e.name.trim()}.` : `Saved ${e.name}.`);
      folders = await drive.folders();
    } catch (err) {
      saveError = (err as ApiError).message;
    } finally {
      saving = false;
    }
  }

  // Break a stuck lock: a later save by its holder becomes a conflict copy.
  let breaking = $state<FileLock | null>(null);
  let busy = $state(false);
  const fileOf = (p: string) => p.split("/").filter(Boolean).at(-1) ?? p;
  const whereOf = (p: string) => p.split("/").filter(Boolean).slice(0, -1).join(" › ");
  async function breakNow() {
    if (!breaking) return;
    const l = breaking;
    busy = true;
    try {
      await drive.breakLock(l.path);
      locks = locks.filter((x) => x.path !== l.path);
      announce(`Lock broken. ${fileOf(l.path)} is open for everyone again.`);
    } catch (err) {
      announce((err as ApiError).message);
    } finally {
      busy = false;
      breaking = null;
    }
  }
  const since = (l: FileLock) => {
    const d = new Date(l.since || l.expires);
    return d.toLocaleString("en-GB", { weekday: "short", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
  };

  // Take over the folder of someone who left.
  let leaver = $state("");
  let handing = $state(false);
  let handError = $state("");
  async function handOver() {
    handing = false;
    handError = "";
    try {
      const r = await drive.handOver(leaver.trim());
      announce(`The folder passed to you: ${r.folder.split("/").at(-1)}.`);
      leaver = "";
      leavers = await drive.leavers();
    } catch (err) {
      handError = (err as ApiError).status === 404 ? `No folder of ${leaver.trim()} to take over.` : (err as ApiError).message;
    }
  }
  const me = $derived(session.user.toLowerCase());

  // How long versions stay: a shorter rule removes what it no longer keeps at once, so it asks first.
  let rule = $state<Retention | null>(null);
  let stricter = $state<Retention | null>(null);
  let ruleError = $state("");
  // Drawn anew when a change is called off, so the fields show the rule in force again.
  let drawn = $state(0);
  const withCurrent = (opts: number[], now?: number) => (now && !opts.includes(now) ? [...opts, now].sort((a, b) => a - b) : opts);
  const dayOpts = $derived(withCurrent([90, 365, 1095, 3650], rule?.days));
  const maxOpts = $derived(withCurrent([50, 100, 500], rule?.max));
  function pick(next: Retention) {
    if (!rule) return;
    if (next.days < rule.days || next.max < rule.max) stricter = next;
    else void saveRule(next);
  }
  async function saveRule(next: Retention) {
    stricter = null;
    ruleError = "";
    try {
      rule = await drive.setRetention(next);
      announce(`Versions now stay for ${keepFor(rule.days)}, at most ${rule.max} for each file.`);
    } catch (err) {
      ruleError = (err as ApiError).message;
      // The refused value stays out of the fields: they show the rule in force.
      drawn++;
    }
  }
  const stricterText = $derived.by(() => {
    if (!stricter || !rule) return "";
    const parts = [];
    if (stricter.days < rule.days) parts.push(`older than ${keepFor(stricter.days)}`);
    if (stricter.max < rule.max) parts.push(`beyond the newest ${stricter.max} of a file`);
    return `Versions ${parts.join(" and ")} go now, for good, in every file of the drive. The newest version of each file stays.`;
  });
</script>

<section id="adm-drive" aria-labelledby="adm-drive-h" class="card section" data-testid="admin-drive">
  <div class="section-head">
    <span class="mark" aria-hidden="true"><Icon name="folder" /></span>
    <span class="section-text"><h2 id="adm-drive-h" class="t-display-s strong">Top-level folders</h2>
      <span class="muted t-small">Each folder opens to a group, the same groups as for mail. Everything inside follows the folder. Change who is in a group and the folder opens or closes for them within a minute.</span></span>
    {#if folders}<button type="button" class="btn btn-primary btn-s press focus" onclick={() => edit()} data-testid="new-top-folder">New top-level folder</button>{/if}
  </div>

  {#if off}
    <p class="muted t-small">The drive is off on this server: fluyo serve runs without --drive-dir.</p>
  {:else if error}
    <p class="error t-small">The folders did not load. {error.message} <button type="button" class="btn btn-s press focus" onclick={load}>Try again</button></p>
  {:else if folders}
    <div class="scroll">
      <table>
        <thead><tr><th>Folder</th><th>Open to group</th><th>Links outside</th><th><span class="sr">Edit</span></th></tr></thead>
        <tbody>
          {#each folders as f (f.name)}
            <tr data-testid="top-folder">
              <td><a href={href("/" + f.name)} onclick={(e) => nav(e, href("/" + f.name))} class="folder focus"><Icon name="folder" />{f.name}</a></td>
              <td>{#if f.groups.length}{#each f.groups as g (g.group)}<span class="group"><span>{groupName(g.group)}</span><span class="muted t-small">{g.group}, {g.access === "write" ? "may change" : "may read"}</span></span>{/each}
                {:else}<span class="muted">Nobody yet</span>{/if}</td>
              <td><span class="chip t-caption" class:allowed={f.links}>{f.links ? "Allowed" : "Not allowed"}</span></td>
              <td class="right"><button type="button" class="btn btn-s press focus" onclick={() => edit(f)} aria-label={`Edit ${f.name}`}>Edit</button></td>
            </tr>
          {:else}
            <tr><td colspan="4" class="muted">No top-level folders yet. Make one for each group that shares files.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
    <p class="muted t-small">Links outside is kept for each folder; links to files and folders follow it once people can make them.</p>
  {/if}

  <div class="own">
    <span class="label t-small">Folders of their own</span>
    <span class="t-small ink-2">Each person has one folder of their own. It belongs to the organisation: when someone leaves, take theirs over and move what you keep into a top-level folder.</span>
    {#each leavers as l (l.folder)}
      <div class="leaver" data-testid="leaver">
        <Icon name="folder" />
        <span class="row-text"><span class="t-ui">{l.folder}, {l.items === 1 ? "1 item" : `${l.items} items`}</span>
          <span class="muted t-small">{l.owner === me ? "Passed to you; nobody else opens it." : `Passed to ${l.owner}.`}</span></span>
        {#if l.owner === me}<a href={href(`/${People}/${l.folder}`)} onclick={(e) => nav(e, href(`/${People}/${l.folder}`))} class="btn btn-s press focus">Open</a>{/if}
      </div>
    {/each}
    <form class="take" onsubmit={(e) => { e.preventDefault(); if (leaver.trim()) handing = true; }}>
      <label class="field"><span class="label t-small">Take over the folder of someone who left</span>
        <input type="text" class="input focus" bind:value={leaver} placeholder="Their account name, such as sanne@example.com" autocomplete="off" data-testid="leaver-name" /></label>
      <button type="submit" class="btn btn-s press focus" disabled={!leaver.trim()}>Take it over</button>
    </form>
    {#if handError}<p class="error t-small" role="alert">{handError}</p>{/if}
  </div>
</section>

{#if rule}
  <section aria-labelledby="adm-versions-h" class="card section" data-testid="admin-versions">
    <div class="section-head">
      <span class="mark" aria-hidden="true"><Icon name="clock" /></span>
      <span class="section-text"><h2 id="adm-versions-h" class="t-display-s strong">Versions</h2>
        <span class="muted t-small">Every save keeps a version. Older ones go after the time below; restoring one never removes another.</span></span>
    </div>
    {#key drawn}<div class="rule">
      <label class="field"><span class="label t-small">Keep versions for</span>
        <select class="input focus" value={rule.days} onchange={(e) => rule && pick({ ...rule, days: Number(e.currentTarget.value) })} data-testid="keep-days">
          {#each dayOpts as d (d)}<option value={d}>{keepFor(d).replace(/^a /, "1 ")}</option>{/each}
        </select></label>
      <label class="field"><span class="label t-small">At most per file</span>
        <select class="input focus" value={rule.max} onchange={(e) => rule && pick({ ...rule, max: Number(e.currentTarget.value) })} data-testid="keep-max">
          {#each maxOpts as m (m)}<option value={m}>{m.toLocaleString("en-GB")}</option>{/each}
        </select></label>
    </div>{/key}
    {#if ruleError}<p class="error t-small" role="alert">Not saved. {ruleError}</p>{/if}
  </section>
{/if}

<section aria-labelledby="adm-locks-h" class="card section" data-testid="admin-locks">
  <div class="section-head">
    <span class="mark" aria-hidden="true"><Icon name="lock" /></span>
    <span class="section-text"><h2 id="adm-locks-h" class="t-display-s strong">Open files, locked for others</h2>
      <span class="muted t-small">Word, Excel and mounted drives lock a file while someone has it open. A lock ends after an hour unless the program renews it. Break one when it is stuck, for example when a computer left on keeps a file open.</span></span>
  </div>
  {#if locks.length}
    <div class="scroll">
      <table>
        <thead><tr><th>File</th><th>Locked by</th><th>Since</th><th><span class="sr">Break</span></th></tr></thead>
        <tbody>
          {#each locks as l (l.path)}
            <tr data-testid="lock-row">
              <td><span class="row-text"><span class="t-ui name">{fileOf(l.path)}</span><span class="muted t-small">{whereOf(l.path) || "The drive"}</span></span></td>
              <td>{l.user}</td>
              <td class="ink-2">{since(l)}</td>
              <td class="right"><button type="button" class="btn btn-s press focus" onclick={() => (breaking = l)}>Break the lock</button></td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {:else}
    <p class="muted t-small">No file is locked now.</p>
  {/if}
</section>

{#if editing}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="scrim" onclick={(e) => e.target === e.currentTarget && (editing = null)} onkeydown={(e) => e.key === "Escape" && (editing = null)}>
    <div role="dialog" aria-modal="true" use:modal aria-labelledby="tf-h" class="dialog card pop-in" data-testid="top-folder-dialog">
    <form class="form" onsubmit={(e) => { e.preventDefault(); void save(); }}>
      <div class="intro">
        <h2 id="tf-h" class="t-display-m">{editing.fresh ? "New top-level folder" : `Edit ${editing.name}`}</h2>
        <p class="ink-2 t-small">{editing.fresh ? "It shows at the top of the drive for everyone in the group you pick." : "Everything inside follows the folder."}</p>
      </div>
      {#if editing.fresh}
        <label class="field"><span class="label t-small">Name</span><input type="text" class="input focus" bind:value={editing.name} autocomplete="off" data-testid="top-folder-name" /></label>
      {/if}
      {#each editing.groups as g, i (g.group)}
        <div class="linked">
          <span class="row-text"><span class="t-ui">{groupName(g.group)}</span><span class="muted t-small">{g.group}</span></span>
          <select class="input focus narrow" bind:value={g.access} aria-label={`What ${groupName(g.group)} may do`}><option value="write">May change</option><option value="read">May read</option></select>
          <button type="button" class="btn btn-s btn-ghost press focus" onclick={() => editing?.groups.splice(i, 1)}>Remove</button>
        </div>
      {/each}
      <div class="pair">
        <label class="field"><span class="label t-small">{editing.groups.length ? "Also open to group" : "Open to group"}</span>
          <input type="text" class="input focus" bind:value={editing.add} placeholder="The group's address, such as finance@example.com" autocomplete="off" data-testid="top-folder-group" />
          <span class="muted t-caption">The same groups as for mail.</span></label>
        <label class="field"><span class="label t-small">Its members</span>
          <select class="input focus" bind:value={editing.access}><option value="write">May change</option><option value="read">May read</option></select></label>
      </div>
      <label class="field"><span class="label t-small">Links outside</span>
        <select class="input focus" bind:value={editing.links} data-testid="top-folder-links"><option value={true}>Allowed</option><option value={false}>Not allowed</option></select>
        <span class="muted t-caption">Change it later with Edit in the folder list.</span></label>
      {#if saveError}<p class="error t-small" role="alert">Not saved. {saveError}</p>{/if}
      <div class="actions">
        <button type="button" class="btn btn-l press focus" onclick={() => (editing = null)}>Cancel</button>
        <button type="submit" class="btn btn-primary btn-l press focus" disabled={saving}>{editing.fresh ? "Make the folder" : "Save"}</button>
      </div>
    </form>
    </div>
  </div>
{/if}

{#if breaking}
  <ConfirmDialog title={`Break ${breaking.user}’s lock?`} icon="lock" confirm="Break the lock" cancel="Keep the lock" {busy}
    text={`${fileOf(breaking.path)} opens for everyone again. If ${breaking.user} still has it open and saves, that save lands beside it as a conflict copy, so nothing is lost.`}
    onconfirm={breakNow} oncancel={() => (breaking = null)} />
{/if}

{#if stricter}
  {@const next = stricter}
  <ConfirmDialog title={next.days < (rule?.days ?? 0) ? `Keep versions for ${keepFor(next.days)}?` : `Keep at most ${next.max} for each file?`} icon="clock"
    confirm="Change the rule" cancel="Keep the rule" text={stricterText}
    onconfirm={() => saveRule(next)} oncancel={() => { stricter = null; drawn++; }} />
{/if}

{#if handing}
  <ConfirmDialog title={`Take over ${leaver.trim()}’s folder?`} icon="folder" confirm="Take it over" cancel="Cancel"
    text="From now on only you open it, under People in your drive, and the person no longer does. Its files and versions stay as they are, and its locks end."
    onconfirm={handOver} oncancel={() => (handing = false)} />
{/if}

<style>
  .section { padding: var(--space-6) var(--space-7); display: flex; flex-direction: column; gap: var(--space-5); scroll-margin-top: var(--space-6); }
  .section-head { display: flex; gap: var(--space-3); align-items: flex-start; flex-wrap: wrap; }
  .section-text { flex: 1 1 var(--header-text-basis); display: flex; flex-direction: column; gap: var(--space-1); }
  .mark { width: var(--control-m); height: var(--control-m); flex: none; border-radius: var(--radius-input); display: flex; align-items: center; justify-content: center; background: var(--accent-tint); color: var(--accent-ink); }
  .strong { margin: 0; font-weight: var(--ui-weight); }
  .scroll { overflow-x: auto; }
  table { width: 100%; border-collapse: collapse; }
  th { padding: var(--space-2) var(--space-3); text-align: left; font-size: var(--small-size); font-weight: var(--ui-weight); color: var(--label); }
  td { padding: var(--space-3); border-top: var(--hairline) solid var(--divider); vertical-align: middle; font-size: var(--small-size); }
  .right { text-align: right; }
  .folder { display: inline-flex; align-items: center; gap: var(--space-2); color: var(--ink); font-weight: var(--ui-weight); text-decoration: none; border: var(--hairline) solid transparent; border-radius: var(--radius-input); }
  .group { display: flex; flex-direction: column; }
  .chip { display: inline-flex; align-items: center; min-height: var(--badge); padding: 0 var(--space-2); border-radius: var(--radius-pill); background: var(--surface-chip); color: var(--ink-2); font-weight: var(--ui-weight); white-space: nowrap; }
  .chip.allowed { background: var(--avatar-green); color: var(--avatar-green-ink); }
  .own { display: flex; flex-direction: column; gap: var(--space-2); padding-top: var(--space-4); border-top: var(--hairline) solid var(--divider); }
  .label { font-weight: var(--ui-weight); color: var(--label); }
  .ink-2 { color: var(--ink-2); }
  .leaver { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); padding: var(--space-3) var(--space-4); border-radius: var(--radius-input); background: var(--ground); border: var(--hairline) solid var(--border); }
  .leaver a { text-decoration: none; }
  .row-text { flex: 1 1 var(--step-basis); min-width: 0; display: flex; flex-direction: column; }
  .name { overflow-wrap: anywhere; }
  .rule { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(var(--step-basis), 100%), 1fr)); gap: var(--space-4) var(--space-8); }
  .take { display: flex; flex-wrap: wrap; align-items: flex-end; gap: var(--space-2); }
  .take .field { flex: 1 1 var(--header-text-basis); }
  .field { display: flex; flex-direction: column; gap: var(--space-2); min-width: 0; }
  .input { min-height: var(--control-l); padding: 0 var(--space-3); box-sizing: border-box; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); background: var(--surface); font: inherit; font-size: var(--body-size); color: var(--ink); width: 100%; }
  .narrow { width: auto; }
  .error { margin: 0; color: var(--status-error-fg); }
  .scrim { position: fixed; inset: 0; z-index: 8; display: flex; align-items: flex-start; justify-content: center; padding: var(--space-16) var(--space-6); background: var(--scrim); }
  .dialog { width: 100%; max-width: var(--page-basis); max-height: calc(100vh - var(--space-16) * 2); overflow: auto; padding: var(--space-7); display: flex; flex-direction: column; gap: var(--space-4); box-shadow: var(--shadow-dialog); }
  .form { display: flex; flex-direction: column; gap: var(--space-4); }
  .intro { display: flex; flex-direction: column; gap: var(--space-1); }
  .intro h2, .intro p { margin: 0; }
  .linked { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); padding: var(--space-2) var(--space-3); border-radius: var(--radius-input); background: var(--ground); }
  .pair { display: grid; grid-template-columns: minmax(0, 2fr) minmax(0, 1fr); gap: var(--space-3); align-items: start; }
  .actions { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: var(--space-2); }
  p { margin: 0; }
</style>
