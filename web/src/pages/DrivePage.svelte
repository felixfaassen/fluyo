<script lang="ts">
  import { tick, untrack } from "svelte";
  import ConfirmDialog from "../components/ConfirmDialog.svelte";
  import DriveMove from "../components/DriveMove.svelte";
  import DocOpen from "../components/DocOpen.svelte";
  import DriveLightbox from "../components/DriveLightbox.svelte";
  import Icon from "../components/Icon.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { ApiError } from "../lib/api";
  import {
    baseName, conflictOf, dav, drive, ensureDir, href, itemCount, join, kindOf, mkdir, move, openTo, People, readEntries, remove, segments, size,
    sorted, tally, tiles, trees, upload, type Access, type Entry, type Item, type Listing, type Tally, type Tree,
  } from "../lib/drive";
  import { andList, firstName, listTime } from "../lib/format";
  import { decide, desktopApp, desktopHref, deviceChoice, editorHref, isPhone, kindInfo, officeKind, opening, type Opening, type Stage } from "../lib/opening";
  import { announce, cursor, go, nav, session } from "../lib/state.svelte";

  // Drive canvas rows 1, 2 and 7: All folders, a folder with its files, upload of files and folders by
  // button or by dropping, a new folder and a rename in place, move with who gains and loses access,
  // delete after asking (a folder with what is in it), the preview or the versions of a file as a
  // lightbox over the list, and the states: a locked file, a conflict copy, a folder closed to you,
  // empty and not loaded. Writes go over WebDAV with the session cookie.
  let { path }: { path: string } = $props();

  const own = $derived(`/${People}/${session.user.toLowerCase()}`);
  let listing = $state<Listing | null>(null);
  let error = $state<ApiError | null>(null);
  let picked = $state<string[]>([]);
  let preview = $state("");
  let panel = $state<"preview" | "versions">("preview");
  let editing = $state<{ kind: "new" | "rename"; name: string; value: string } | null>(null);
  let editError = $state("");
  let dialog = $state<"move" | "delete" | null>(null);
  let doomed = $state<string[]>([]);
  let busy = $state(false);
  let fresh = $state<string[]>([]);
  let dragging = $state(0);
  let picker = $state<HTMLInputElement>();
  let folderPicker = $state<HTMLInputElement>();

  let ctl: AbortController | null = null;
  async function load(quiet = false) {
    ctl?.abort();
    const c = (ctl = new AbortController());
    if (!quiet) [listing, error] = [null, null];
    try {
      const l = await drive.list(path, c.signal);
      if (c.signal.aborted) return;
      [listing, error] = [l, null];
    } catch (e) {
      if (!c.signal.aborted) error = e as ApiError;
    }
  }
  $effect(() => {
    void path;
    untrack(() => {
      [picked, preview, panel, editing, dialog, fresh] = [[], "", "preview", null, null, []];
      void load();
    });
    return () => ctl?.abort();
  });

  const atRoot = $derived(path === "/");
  // All folders shows the top-level folders; your own folder has a sidebar entry of its own.
  const items = $derived(listing ? sorted(listing.items.filter((i) => !(atRoot && i.name === People))) : []);
  const access = $derived<Access>(listing?.access ?? { write: false, own: false, groups: [] });
  const canWrite = $derived(access.write && !atRoot && path !== `/${People}`);

  /** What a folder is called: your own folder is Your folder. */
  function label(p: string): string {
    if (p === "/") return "All folders";
    if (p === own) return "Your folder";
    const s = segments(p);
    if (s[0] === People && s.length === 2) return s[1];
    return s.at(-1) ?? "";
  }
  /** A path as words: Projects › Havenkwartier, Your folder › Notes. */
  function where(p: string): string {
    const s = segments(p);
    const out: string[] = [];
    for (let i = 1; i <= s.length; i++) {
      const sub = "/" + s.slice(0, i).join("/");
      if (sub === `/${People}` && s.length > 1) continue;
      out.push(label(sub));
    }
    return out.join(" › ") || "All folders";
  }
  const title = $derived(label(path));
  const crumbs = $derived.by(() => {
    const s = segments(path);
    const out = [{ label: "Drive", href: "/drive" }];
    for (let i = 1; i < s.length; i++) {
      const sub = "/" + s.slice(0, i).join("/");
      if (sub === `/${People}`) continue;
      out.push({ label: label(sub), href: href(sub) });
    }
    return atRoot ? [] : out;
  });
  const groups = $derived(access.groups.map((g) => g.group.split("@")[0]));
  const audience = $derived(access.own ? "Only you can open what you put here." : groups.length ? `Everyone in ${andList(groups)} can open what you put here.` : "");
  const subtitle = $derived(atRoot ? "The top-level folders open to you" : openTo(access));
  const count = $derived(atRoot ? `${items.length} folder${items.length === 1 ? "" : "s"}` : itemCount(items.length));

  // A conflict copy beside its original: the first one gets the banner.
  const conflict = $derived.by(() => {
    for (const it of items) {
      const c = conflictOf(it.name);
      if (c && items.some((x) => x.name === c.original)) return { copy: it.name, ...c };
    }
    return null;
  });

  const changed = (iso: string) => {
    const t = listTime(iso, new Date());
    return /^\d\d:\d\d$/.test(t) ? `Today, ${t}` : t;
  };
  const byName = (name: string) => items.find((i) => i.name === name);
  const selected = $derived(items.filter((i) => picked.includes(i.name)));
  function tickRow(name: string) {
    picked = picked.includes(name) ? picked.filter((x) => x !== name) : [...picked, name];
  }
  const allPicked = $derived(items.length > 0 && picked.length === items.length);

  // Where Office files open (row 8): the person's choice per kind, read once with the drive.
  let settings = $state<Opening | null>(null);
  $effect(() => untrack(() => void opening.get().then((o) => (settings = o), () => {})));
  let asking = $state<{ name: string; stage: Stage; phone: boolean } | null>(null);
  const askedItem = $derived(asking ? byName(asking.name) : undefined);

  /** Has the desktop program open the file from the drive: the computer hands the address to Word. */
  function launch(name: string) {
    const to = desktopHref(join(path, name));
    if (!to) return;
    const a = document.createElement("a");
    a.href = to;
    document.body.append(a);
    a.click();
    a.remove();
    const k = officeKind(name);
    announce(`${k ? kindInfo[k].app : (desktopApp(name)?.app ?? "The program")} is opening ${name} from the drive.`);
  }

  function open(e: MouseEvent, it: Item) {
    if (e.metaKey || e.ctrlKey || e.shiftKey) return;
    e.preventDefault();
    if (it.dir) return go(href(join(path, it.name)));
    const phone = isPhone();
    const d = decide(it, settings, session.user, phone, deviceChoice());
    if (d.act === "browser") go(editorHref(join(path, it.name)));
    else if (d.act === "desktop") launch(it.name);
    else if (d.act === "ask") asking = { name: it.name, stage: d.stage, phone };
    else [preview, panel] = [it.name, "preview"];
  }

  // The list draws only the rows near the screen once it is long: a folder of 10,000 files scrolls as one list.
  const many = 200;
  const overscan = 12;
  let listEl = $state<HTMLDivElement>();
  let rowH = $state(64);
  let first = $state(0);
  let shown = $state(60);
  let topEl = $state<HTMLDivElement>();
  let seen = $state([0, 0]);
  function measure() {
    if (!listEl || !topEl || items.length <= many) return;
    const rows = listEl.querySelectorAll<HTMLElement>("[data-row]");
    const was = rowH;
    if (rows.length) rowH = Math.max(1, [...rows].reduce((n, r) => n + r.offsetHeight, 0) / rows.length);
    shown = Math.ceil(window.innerHeight / rowH) + overscan * 2;
    const top = topEl.getBoundingClientRect().top;
    seen = [Math.max(0, Math.floor(-top / rowH)), Math.max(0, Math.floor((window.innerHeight - top) / rowH) - 1)];
    first = Math.max(0, Math.min(seen[0] - overscan, items.length - shown + overscan));
    // The rows drawn may differ from the estimate: measure once more once they are on the page.
    if (Math.abs(rowH - was) > 0.5) requestAnimationFrame(measure);
  }
  let frame = 0;
  const onscroll = () => {
    cancelAnimationFrame(frame);
    frame = requestAnimationFrame(measure);
  };
  $effect(() => {
    void items.length;
    tick().then(measure);
  });
  const windowed = $derived(items.length > many);
  const start = $derived(windowed ? first : 0);
  const end = $derived(windowed ? Math.min(items.length, first + shown) : items.length);
  const visible = $derived(items.slice(start, end));
  const onScreen = $derived.by(() => {
    if (!windowed) return null;
    const a = Math.min(items.length - 1, seen[0]), b = Math.min(items.length - 1, seen[1]);
    return items.length ? { from: items[a].name, to: items[Math.max(a, b)].name } : null;
  });

  // New folder and rename, in place: ↵ makes it, Esc stops.
  async function startNew() {
    editing = { kind: "new", name: "", value: "" };
    editError = "";
    window.scrollTo(0, 0);
    await tick();
    document.getElementById("drive-edit")?.focus();
  }
  async function startRename(name: string) {
    editing = { kind: "rename", name, value: name };
    editError = "";
    await tick();
    const f = document.getElementById("drive-edit") as HTMLInputElement | null;
    f?.focus();
    const dot = name.lastIndexOf(".");
    f?.setSelectionRange(0, dot > 0 && !byName(name)?.dir ? dot : name.length);
  }
  async function finishEdit() {
    if (!editing) return;
    const e = editing;
    const value = e.value.trim();
    if (!value) return void (editError = "A name can't be empty.");
    if (e.kind === "rename" && value === e.name) return void (editing = null);
    try {
      if (e.kind === "new") await mkdir(join(path, value));
      else await move(join(path, e.name), join(path, value));
    } catch (err) {
      editError = (err as ApiError).message;
      return;
    }
    editing = null;
    picked = [];
    if (preview === e.name) preview = value;
    announce(e.kind === "new" ? `Made the folder ${value}.` : `Renamed ${e.name} to ${value}.`);
    await load(true);
  }
  function editKey(ev: KeyboardEvent) {
    if (ev.key === "Enter") {
      ev.preventDefault();
      void finishEdit();
    } else if (ev.key === "Escape") {
      ev.preventDefault();
      ev.stopPropagation();
      editing = null;
    }
  }

  // Move, with undo.
  async function moveTo(dest: string) {
    // Undo may run later from another page (z): it keeps the folder the items came from.
    const src = path, srcLabel = where(path);
    const names = dialog === "move" ? [...doomed] : [];
    dialog = null;
    const done: string[] = [];
    let failed: ApiError | null = null;
    for (const n of names) {
      try {
        await move(join(src, n), join(dest, n));
        done.push(n);
      } catch (e) {
        failed = e as ApiError;
      }
    }
    picked = [];
    await load(true);
    if (failed) return void announce(`${done.length ? `Moved ${done.length} of ${names.length}. ` : ""}${failed.message}`);
    const what = names.length === 1 ? names[0] : `${names.length} items`;
    announce(`Moved ${what} to ${where(dest)}.`, async () => {
      let back = 0;
      let refused: ApiError | null = null;
      for (const n of done) {
        try {
          await move(join(dest, n), join(src, n));
          back++;
        } catch (e) {
          refused = e as ApiError;
        }
      }
      await load(true);
      if (refused) return void announce(`${back ? `Moved ${back} of ${done.length} back to ${srcLabel}. ` : ""}${refused.message}`);
      announce(`${what} back in ${srcLabel}.`);
    });
  }

  // A folder's delete names what goes with it, counted all the way down before the dialog asks.
  let tallies = $state<Record<string, Tally | null>>({});
  let tallyCtl: AbortController | null = null;
  function countDoomed() {
    tallyCtl?.abort();
    const c = (tallyCtl = new AbortController());
    const dirs = doomed.filter((n) => byName(n)?.dir);
    tallies = Object.fromEntries(dirs.map((n) => [n, null]));
    for (const n of dirs) {
      tally(join(path, n), c.signal).then(
        (t) => !c.signal.aborted && (tallies[n] = t),
        () => !c.signal.aborted && (tallies[n] = { items: byName(n)?.items ?? 0 }),
      );
    }
  }
  const counting = $derived(Object.values(tallies).some((t) => t === null));
  // Keep it, a finished delete or another folder ends the count: a deep folder stops listing.
  $effect(() => {
    if (dialog !== "delete") tallyCtl?.abort();
  });

  /**
   * What a refused delete says: a folder with a file open below names the file and who has it. The count
   * notes locks on files only; a folder below locked as a whole (depth infinity) gets the general words.
   */
  function refusal(name: string, e: ApiError): ApiError {
    if (e.status !== 423 || !byName(name)?.dir) return e;
    const l = tallies[name]?.locked;
    const msg = l
      ? `${name} stays: ${firstName(l.by)} has ${baseName(l.path)} open in it. Delete the folder once that file is closed.`
      : `${name} stays: a file in it is open in a program on someone's computer. Delete the folder once that file is closed.`;
    return new ApiError(e.status, msg, e.requestId);
  }

  async function deleteNow() {
    busy = true;
    const names = [...doomed];
    let failed: ApiError | null = null;
    for (const n of names) {
      try {
        await remove(join(path, n));
      } catch (e) {
        failed = refusal(n, e as ApiError);
      }
    }
    busy = false;
    dialog = null;
    picked = picked.filter((n) => !names.includes(n));
    if (names.includes(preview)) preview = "";
    await load(true);
    announce(failed ? failed.message : `Deleted ${names.length === 1 ? names[0] : `${names.length} items`}.`);
  }
  const deleteText = $derived.by(() => {
    const parts = doomed.map((n) => {
      if (!byName(n)?.dir) return n;
      const t = tallies[n];
      if (t === null) return `${n}, with everything in it,`;
      return t?.items ? `${n}, with the ${itemCount(t.items).toLowerCase()} in it,` : n;
    });
    const whom = access.own ? "disappear from your folder" : `disappear for everyone in ${andList(groups) || title}`;
    return `${andList(parts)} ${whom} and from every computer where the drive is mounted. You can't bring ${doomed.length === 1 ? "it" : "them"} back from here.`;
  });

  function ask(kind: "move" | "delete", names: string[]) {
    doomed = names;
    dialog = kind;
    if (kind === "delete") countDoomed();
  }

  function download(names: string[]) {
    for (const n of names) {
      const a = document.createElement("a");
      a.href = dav(join(path, n));
      a.download = n;
      document.body.append(a);
      a.click();
      a.remove();
    }
  }

  // Upload: by the buttons or dropped on the list; one file after another, each in parts. A folder makes
  // its tree in the folder it went to (MKCOL per folder) and has one row in the tray over all its files.
  interface Up {
    id: number; name: string; dir: string; size: number; sent: number; state: "waiting" | "uploading" | "paused" | "done" | "failed"; error?: string;
    /** For a folder: how many files it holds, how many it has tried and how many of those did not go in. */
    files?: number; done?: number; missed?: number;
  }
  type Job = { id: number; dir: string; file: File } | { id: number; dir: string; tree: Tree };
  let ups = $state<Up[]>([]);
  let trayOpen = $state(false);
  let running = false;
  let nextId = 0;
  function enqueue(jobs: Job[], rows: Up[]) {
    if (!jobs.length || !canWrite) return;
    if (ups.every((u) => u.state === "done" || u.state === "failed")) ups = [];
    ups = [...ups, ...rows];
    trayOpen = true;
    void run(jobs);
  }
  function add(files: FileList | File[] | null) {
    const dir = path;
    const list = [...(files ?? [])].map((file) => ({ id: nextId++, dir, file }));
    enqueue(list, list.map(({ id, file }) => ({ id, name: file.name, dir, size: file.size, sent: 0, state: "waiting" })));
  }
  function addFolders(entries: Entry[]) {
    const dir = path;
    const list = trees(entries).map((tree) => ({ id: nextId++, dir, tree }));
    enqueue(list, list.map(({ id, tree }) => ({ id, name: tree.name, dir, size: tree.size, sent: 0, state: "waiting", files: tree.files.length, done: 0 })));
  }
  let pending: Job[] = [];
  async function run(queue: Job[]) {
    pending.push(...queue);
    if (running) return;
    running = true;
    while (pending.length) {
      const job = pending.shift()!;
      const set = (patch: Partial<Up>) => {
        const i = ups.findIndex((u) => u.id === job.id);
        if (i >= 0) ups[i] = { ...ups[i], ...patch };
      };
      set({ state: "uploading" });
      try {
        if ("file" in job) {
          const put = await upload(job.file, join(job.dir, job.file.name), (p) => set({ sent: p.sent, state: p.waiting ? "paused" : "uploading" }));
          set({ state: "done", sent: job.file.size });
          if (job.dir === path) {
            fresh = [...fresh, baseName(put.path)];
            await load(true);
          }
          if (put.conflictOf) announce(`Someone has ${baseName(put.conflictOf)} open. Your upload is kept beside it as ${baseName(put.path)}.`);
        } else {
          const { tree, dir } = job;
          for (const d of tree.dirs) await ensureDir(join(dir, d));
          if (dir === path) {
            if (!fresh.includes(tree.name)) fresh = [...fresh, tree.name];
            await load(true);
          }
          // A file that fails is noted and the rest carry on; only a folder that can't be made stops the upload.
          let before = 0;
          const copies: string[] = [];
          const missed: string[] = [];
          for (const [n, f] of tree.files.entries()) {
            try {
              const put = await upload(f.file, join(dir, f.rel), (p) => set({ sent: before + p.sent, state: p.waiting ? "paused" : "uploading" }));
              if (put.conflictOf) copies.push(baseName(put.path));
            } catch {
              missed.push(baseName(f.rel));
            }
            before += f.file.size;
            set({ sent: before, done: n + 1, missed: missed.length });
          }
          const shown = missed.slice(0, 3).join(", ") + (missed.length > 3 ? ", …" : "");
          set(missed.length ? { state: "failed", error: `${missed.length} of ${tree.files.length} files did not go in: ${shown}` } : { state: "done" });
          if (dir === path) await load(true);
          if (copies.length) announce(`Someone had ${copies.length === 1 ? "a file" : `${copies.length} files`} in ${tree.name} open. Your upload is kept beside ${copies.length === 1 ? "it" : "them"} as a conflict copy.`);
        }
      } catch (e) {
        set({ state: "failed", error: (e as ApiError).message });
        if (job.dir === path) await load(true);
      }
    }
    running = false;
  }
  const several = $derived(new Set(ups.map((u) => u.dir)).size > 1);
  const upTitle = $derived.by(() => {
    const left = ups.filter((u) => u.state !== "done" && u.state !== "failed").length;
    const folders = ups.filter((u) => u.files !== undefined).length, files = ups.length - folders;
    const n = andList([files ? (files === 1 ? "1 file" : `${files} files`) : "", folders ? (folders === 1 ? "1 folder" : `${folders} folders`) : ""].filter(Boolean));
    const dirs = [...new Set(ups.map((u) => u.dir))];
    const to = dirs.length === 1 ? label(dirs[0]) : `${dirs.length} folders`;
    return left ? `Uploading ${n} to ${to}` : ups.some((u) => u.state === "failed") ? `Uploaded ${ups.filter((u) => u.state === "done").length} of ${n}` : `Uploaded ${n} to ${to}`;
  });
  const upState = (u: Up) =>
    u.state === "done" ? "Done" : u.state === "failed" ? (u.files !== undefined && u.missed ? `${u.files - u.missed} of ${u.files} files in` : "Failed") : u.state === "waiting" ? "Waiting" : u.state === "paused" ? "Connection lost, carrying on…"
    : u.files !== undefined ? `${u.done} of ${u.files} files · ${size(u.sent)} of ${size(u.size)}` : `${size(u.sent)} of ${size(u.size)}`;

  // Files and folders dragged over the list.
  const hasFiles = (e: DragEvent) => !!e.dataTransfer?.types.includes("Files");
  function dragenter(e: DragEvent) {
    if (!canWrite || !hasFiles(e)) return;
    e.preventDefault();
    if (!dragging) dropCount = e.dataTransfer?.items.length ?? 0;
    dragging++;
  }
  function dragover(e: DragEvent) {
    if (!canWrite || !hasFiles(e)) return;
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "copy";
  }
  function drop(e: DragEvent) {
    if (!canWrite || !hasFiles(e)) return;
    e.preventDefault();
    dragging = 0;
    // The entries go with the drop event: read them now, the folders' contents after.
    const entries = [...(e.dataTransfer?.items ?? [])].map((i) => i.webkitGetAsEntry?.() ?? null);
    const folders = entries.filter((x): x is FileSystemEntry => !!x?.isDirectory);
    add([...(e.dataTransfer?.files ?? [])].filter((_, i) => !entries[i]?.isDirectory));
    if (folders.length) {
      readEntries(folders).then(addFolders, () => announce("Fluyo could not read the dropped folder. Try Upload folder instead."));
    }
  }
  function pickedFolder(input: HTMLInputElement) {
    addFolders([...(input.files ?? [])].map((file) => ({ rel: file.webkitRelativePath || file.name, file })));
    input.value = "";
  }
  let dropCount = $state(0);

  const errorKind = $derived(error?.status === 403 ? "closed" : error?.status === 404 ? "gone" : error?.status === 501 ? "off" : error ? "error" : "");
  // The lightbox steps through the files of the folder, in the list's order.
  const previewable = $derived(items.filter((i) => !i.dir));
  const previewed = $derived(!!preview && previewable.some((i) => i.name === preview));
</script>

<svelte:window onscroll={onscroll} onresize={onscroll} />

<div class="column wide">
  <header class="head">
    {#if crumbs.length}
      <nav aria-label="Where you are" class="crumbs t-small">
        {#each crumbs as c (c.href)}<a href={c.href} onclick={(e) => nav(e, c.href)} class="crumb focus" data-back={c.href === crumbs.at(-1)?.href ? "" : undefined}>{c.label}</a><span aria-hidden="true">›</span>{/each}
        <span aria-current="page" class="here">{title}</span>
      </nav>
    {/if}
    <div class="title-row">
      <div class="title">
        <h1 class="t-display-xl page-title">{title}</h1>
        {#if listing}
          <p class="muted sub">{#if subtitle}<span class="who"><Icon name="contacts" />{subtitle}</span><span aria-hidden="true">·</span>{/if}<span>{count}</span></p>
        {/if}
      </div>
      {#if canWrite && listing}
        <div class="tools">
          <button type="button" class="btn btn-l press focus" onclick={startNew} data-testid="new-folder"><Icon name="new-folder" />New folder</button>
          <button type="button" class="btn btn-primary btn-l press focus" onclick={() => picker?.click()} data-testid="upload"><Icon name="upload" />Upload</button>
          <button type="button" class="btn btn-l press focus" onclick={() => folderPicker?.click()} data-testid="upload-folder"><Icon name="folder" />Upload folder</button>
          <input bind:this={picker} type="file" multiple class="sr" tabindex="-1" aria-hidden="true" onchange={(e) => { add((e.currentTarget as HTMLInputElement).files); (e.currentTarget as HTMLInputElement).value = ""; }} data-testid="upload-input" />
          <input bind:this={folderPicker} type="file" {...{ webkitdirectory: true }} class="sr" tabindex="-1" aria-hidden="true" onchange={(e) => pickedFolder(e.currentTarget as HTMLInputElement)} data-testid="upload-folder-input" />
        </div>
      {/if}
    </div>
  </header>

  {#if errorKind === "closed"}
    <States title={`${title} is closed to you`} text="You are in no group that opens it, so it is closed to you, on every computer too. What is in it stays there for the people who open it. An admin decides who is in each group."
      action="Go to your own folder" href={href(own)} />
  {:else if errorKind === "gone"}
    <States title={`${title} is not there`} text="Someone may have moved, renamed or deleted it." action="All folders" href="/drive" />
  {:else if errorKind === "off"}
    <States title="The drive is off" text="This Fluyo runs without a drive. Your admin can switch it on." />
  {:else if error}
    <States title={`${title} did not load`} text="Fluyo could not reach the drive. Your files are safe, and mounted drives keep what they have. Try again in a moment."
      {error} onretry={() => load()} action="Back to the drive" href="/drive" />
  {:else if !listing}
    <Skeleton label={`Loading ${title}`} />
  {:else}
    {#if conflict}
      <div role="status" class="banner" data-testid="conflict-banner">
        <span class="mark" aria-hidden="true"><Icon name="copy" /></span>
        <span class="banner-text"><strong>A conflict copy of {conflict.original}</strong>
          <span class="t-small">{firstName(conflict.by)} saved the file at {conflict.at.toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" })} while someone had it open. That save is kept beside it, so nothing was overwritten. Open both, keep what you need in one, and delete the other.</span></span>
        <span class="banner-acts">
          <button type="button" class="btn btn-s press focus" onclick={() => conflict && download([conflict.original, conflict.copy])}>Download both</button>
          {#if canWrite}<button type="button" class="btn btn-s press focus" onclick={() => conflict && ask("delete", [conflict.copy])}>Delete the copy</button>{/if}
        </span>
      </div>
    {/if}

    {#if picked.length}
      <div role="toolbar" aria-label="Selected items" class="selbar" data-testid="drive-selection">
        <strong class="t-small">{picked.length} selected</strong>
        {#if selected.every((i) => !i.dir)}<button type="button" class="btn btn-s press focus" onclick={() => download(picked)}><Icon name="download" />Download</button>{/if}
        {#if canWrite}
          <button type="button" class="btn btn-s press focus" onclick={() => ask("move", picked)}><Icon name="move" />Move</button>
          {#if picked.length === 1}<button type="button" class="btn btn-s press focus" onclick={() => startRename(picked[0])}><Icon name="write" />Rename</button>{/if}
          <button type="button" class="btn btn-s press focus" onclick={() => ask("delete", picked)}><Icon name="trash" />Delete</button>
        {/if}
        <button type="button" class="btn btn-s btn-ghost press focus clear" onclick={() => (picked = [])}>Clear</button>
      </div>
    {/if}

    {#if !items.length && !editing}
      {#if atRoot}
        <States title="No folders open to you yet" text="An admin makes the top-level folders and picks the group that opens each. Your own folder is always there." action="Go to your own folder" href={href(own)} />
      {:else}
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div class="empty" class:over={dragging} ondragenter={dragenter} ondragover={dragover} ondragleave={() => (dragging = Math.max(0, dragging - 1))} ondrop={drop}>
          {#if canWrite}
            <States title={`Nothing in ${title} yet`} text={`Drop files or folders here, or use Upload. ${audience}`} action="Upload files" onaction={() => picker?.click()} />
          {:else}
            <States title={`Nothing in ${title} yet`} text="Nobody has put anything here yet." />
          {/if}
        </div>
      {/if}
    {:else}
      <section aria-labelledby="dl-h" class="listing" ondragenter={dragenter} ondragover={dragover} ondragleave={() => (dragging = Math.max(0, dragging - 1))} ondrop={drop}>
        <h2 id="dl-h" class="section-title">{windowed ? `${items.length.toLocaleString("en-GB")} items` : atRoot ? "Top-level folders by name" : "Folders first, then files by name"}</h2>
        <div class="card list" bind:this={listEl} data-testid="drive-list">
          <div class="row headrow t-small">
            <span>{#if canWrite}<input type="checkbox" class="check" checked={allPicked} onchange={() => (picked = allPicked ? [] : items.map((i) => i.name))} aria-label="Select all" />{/if}</span>
            <span></span><span>Name</span><span class="desktop-only">Changed</span><span class="desktop-only right">Size</span><span></span>
          </div>
          {#if editing?.kind === "new"}
            <div class="row" data-testid="new-folder-row">
              <span></span>
              <span class="tile folder" aria-hidden="true"><Icon name="folder" /></span>
              <span class="text">{@render field("Name of the new folder", "to make it")}</span>
              <span class="desktop-only"></span><span class="desktop-only"></span><span></span>
            </div>
          {/if}
          {#if windowed}<div bind:this={topEl} style="height: {start * rowH}px" aria-hidden="true"></div>{/if}
          {#each visible as it (it.name)}
            {@const full = join(path, it.name)}
            {@const kind = kindOf(it)}
            {@const copy = conflictOf(it.name)}
            {@const on = picked.includes(it.name)}
            <div class="row" class:on class:row-sel={cursor.id === it.name} class:hi={!!copy} data-row={it.name}
              data-label={`${it.name}, ${it.dir ? `folder, ${itemCount(it.items ?? 0)}` : size(it.size)}`} data-testid="drive-row">
              <span>{#if canWrite}<input type="checkbox" class="check" checked={on} onchange={() => tickRow(it.name)} aria-label={`Select ${it.name}`} />{/if}</span>
              <span class="tile t-caption {kind}" aria-hidden="true">{#if it.dir}<Icon name="folder" />{:else}{tiles[kind]}{/if}</span>
              <span class="text">
                {#if editing?.kind === "rename" && editing.name === it.name}
                  {@render field("New name", "to rename")}
                {:else}
                  <a href={it.dir ? href(full) : dav(full)} onclick={(e) => open(e, it)} class="name focus" aria-current={preview === it.name ? "true" : undefined}>{it.name}</a>
                  {#if it.lockedBy || copy || fresh.includes(it.name)}
                    <span class="badges">
                      {#if it.lockedBy}<span class="chip lock t-caption"><Icon name="lock" class="icon-s" />{firstName(it.lockedBy)} has it open</span>{/if}
                      {#if copy}<span class="chip lock t-caption">Conflict copy</span>{/if}
                      {#if fresh.includes(it.name)}<span class="chip new t-caption">New</span>{/if}
                    </span>
                  {/if}
                  <span class="phone-only t-small muted">{changed(it.modified)} · {it.dir ? itemCount(it.items ?? 0) : size(it.size)}</span>
                {/if}
              </span>
              <span class="desktop-only t-small when">{changed(it.modified)}</span>
              <span class="desktop-only t-small muted right">{it.dir ? itemCount(it.items ?? 0) : size(it.size)}</span>
              <details class="more">
                <summary class="icon-btn press focus" aria-label={`More for ${it.name}`}><Icon name="more" /></summary>
                <div role="menu" class="menu card">
                  {#if it.dir}<a role="menuitem" href={href(full)} onclick={(e) => nav(e, href(full))} class="item focus"><Icon name="folder" />Open</a>
                  {:else}
                    {#if officeKind(it.name) && settings?.editor}<a role="menuitem" href={editorHref(full)} onclick={(e) => nav(e, editorHref(full))} class="item focus" data-testid="menu-edit-browser"><Icon name="write" />Edit in the browser</a>{/if}
                    {#if desktopHref(full)}<a role="menuitem" href={desktopHref(full)} class="item focus desktop-only" onclick={(e) => (e.currentTarget as HTMLElement).closest("details")?.removeAttribute("open")} data-testid="menu-open-desktop"><Icon name="external" />Open in {officeKind(it.name) ? kindInfo[officeKind(it.name)!].app : desktopApp(it.name)?.app}</a>{/if}
                    <button type="button" role="menuitem" class="item focus" onclick={(e) => { (e.currentTarget as HTMLElement).closest("details")?.removeAttribute("open"); [preview, panel] = [it.name, "preview"]; }}><Icon name="image" />Preview</button>
                    <a role="menuitem" href={dav(full)} download={it.name} class="item focus"><Icon name="download" />Download</a>
                    <button type="button" role="menuitem" class="item focus" onclick={(e) => { (e.currentTarget as HTMLElement).closest("details")?.removeAttribute("open"); [preview, panel] = [it.name, "versions"]; }}><Icon name="clock" />Versions</button>{/if}
                  {#if canWrite}
                    <button type="button" role="menuitem" class="item focus" onclick={(e) => { (e.currentTarget as HTMLElement).closest("details")?.removeAttribute("open"); void startRename(it.name); }}><Icon name="write" />Rename</button>
                    <button type="button" role="menuitem" class="item focus" onclick={(e) => { (e.currentTarget as HTMLElement).closest("details")?.removeAttribute("open"); ask("move", [it.name]); }}><Icon name="move" />Move</button>
                    <button type="button" role="menuitem" class="item focus" onclick={(e) => { (e.currentTarget as HTMLElement).closest("details")?.removeAttribute("open"); ask("delete", [it.name]); }}><Icon name="trash" />Delete</button>
                  {/if}
                </div>
              </details>
            </div>
          {/each}
          {#if windowed}<div style="height: {(items.length - end) * rowH}px" aria-hidden="true"></div>{/if}
          {#if onScreen}<p class="foot t-small muted" data-testid="drive-range">Showing {onScreen.from} to {onScreen.to} of {items.length.toLocaleString("en-GB")}.</p>{/if}
        </div>
        {#if dragging}
          <div class="drop" data-testid="drop-overlay">
            <span class="drop-mark" aria-hidden="true"><Icon name="upload" class="icon-l" /></span>
            <strong class="t-display-s">Drop to upload {dropCount ? `${dropCount} files` : "files"} to {title}</strong>
            <span class="t-small ink-2">{audience.replace("what you put here", "them")} A file with the same name gets a new version.</span>
          </div>
        {/if}
      </section>
    {/if}
  {/if}
</div>

{#snippet field(name: string, hint: string)}
  <span class="edit">
    <label for="drive-edit" class="sr">{name}</label>
    {#if editing}<input id="drive-edit" type="text" class="input focus" bind:value={editing.value} onkeydown={editKey} placeholder={name} autocomplete="off" data-testid="drive-edit" />{/if}
    <span class="t-caption muted keys"><kbd class="key">↵</kbd>{hint}<kbd class="key">Esc</kbd>to stop</span>
    {#if editError}<span class="t-small error" role="alert">{editError}</span>{/if}
  </span>
{/snippet}

{#if trayOpen && ups.length}
  <section aria-labelledby="up-h" class="tray card" data-testid="upload-tray">
    <div class="tray-head"><h2 id="up-h" role="status" class="t-ui">{upTitle}</h2>
      <button type="button" class="btn btn-s btn-ghost press focus" onclick={() => (trayOpen = false)}>{ups.every((u) => u.state === "done" || u.state === "failed") ? "Close" : "Hide"}</button></div>
    {#each ups as u, i (i)}
      <div class="up">
        <span class="up-line t-small"><span class="ellipsis up-name">{u.name}{#if several}<span class="muted"> · {label(u.dir)}</span>{/if}</span><span class="muted up-state" class:error={u.state === "failed"}>{upState(u)}</span></span>
        <span role="progressbar" aria-label={u.name} aria-valuenow={u.size ? Math.round((u.sent / u.size) * 100) : u.state === "done" ? 100 : 0} aria-valuemin="0" aria-valuemax="100" class="bar">
          <span class="fill" class:done={u.state === "done"} style="width: {u.size ? (u.sent / u.size) * 100 : u.state === "done" ? 100 : 0}%"></span></span>
        {#if u.error}<span class="t-caption error">{u.error}</span>{/if}
      </div>
    {/each}
    <span class="t-small muted">Large files go in parts. If the connection drops, the upload carries on where it stopped.</span>
  </section>
{/if}

{#if asking && askedItem}
  <DocOpen item={askedItem} path={join(path, asking?.name ?? "")} stage={asking?.stage ?? "choice"} {settings} phone={!!asking?.phone} onclose={() => { asking = null; void opening.get().then((o) => (settings = o), () => {}); }} />
{/if}

{#if previewed}
  <DriveLightbox files={previewable} name={preview} {path} where={where(path)} folder={title} {canWrite} who={firstName} editor={!!settings?.editor} bind:panel
    onstep={(n) => (preview = n)} onclose={() => (preview = "")} onrestored={() => load(true)} />
{/if}

{#if dialog === "move"}
  <DriveMove names={doomed} from={path} {access} {own} label={where} onmove={moveTo} oncancel={() => (dialog = null)} />
{:else if dialog === "delete"}
  <ConfirmDialog title={`Delete ${doomed.length === 1 ? doomed[0] : `${doomed.length} items`}?`} text={deleteText} confirm="Delete" cancel={doomed.length === 1 ? "Keep it" : "Keep them"}
    busy={busy || counting} onconfirm={deleteNow} oncancel={() => (dialog = null)} />
{/if}

<style>
  .wide { max-width: var(--decide-max); gap: var(--space-6); }
  .head { display: flex; flex-direction: column; gap: var(--space-3); }
  .crumbs { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); color: var(--muted); }
  .crumb { color: var(--ink-2); text-decoration: none; font-weight: var(--ui-weight); border: var(--hairline) solid transparent; border-radius: var(--radius-input); }
  .here { color: var(--ink); }
  .title-row { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: var(--space-4) var(--space-6); }
  .title { display: flex; flex-direction: column; gap: var(--space-1); flex: 1 1 var(--header-text-basis); min-width: 0; }
  .title h1 { overflow-wrap: anywhere; }
  .sub { margin: 0; display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-1) var(--space-2); }
  .who { display: inline-flex; align-items: center; gap: var(--space-2); }
  .tools { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .banner { display: flex; flex-wrap: wrap; align-items: flex-start; gap: var(--space-3) var(--space-4); padding: var(--space-4) var(--space-5); border-radius: var(--radius-card); background: var(--status-remind-bg); color: var(--ink); }
  .mark { width: var(--avatar-m); height: var(--avatar-m); flex: none; border-radius: var(--radius-input); display: flex; align-items: center; justify-content: center; background: var(--surface); color: var(--status-remind-fg); }
  .banner-text { flex: 1 1 var(--page-basis); min-width: 0; display: flex; flex-direction: column; gap: var(--space-1); }
  .banner-text strong { font-weight: var(--body-strong-weight); }
  .banner-text .t-small { color: var(--ink-2); }
  .banner-acts { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .selbar { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); padding: var(--space-2) var(--space-2) var(--space-2) var(--space-5); border-radius: var(--radius-pill); background: var(--surface); border: var(--hairline) solid var(--border-control); box-shadow: var(--shadow-raised); position: sticky; top: var(--space-4); z-index: 4; }
  .selbar strong { margin-right: var(--space-2); font-weight: var(--body-strong-weight); }
  .selbar .clear { margin-left: auto; }
  .empty { border: calc(var(--hairline) * 2) dashed var(--border-dashed); border-radius: var(--radius-card); }
  .empty.over { border-color: var(--accent); background: var(--accent-tint); }
  .listing { min-width: 0; display: flex; flex-direction: column; gap: var(--space-3); position: relative; }
  .list { display: flex; flex-direction: column; }
  .row {
    display: grid; grid-template-columns: var(--space-6) var(--avatar-xl) minmax(0, 1fr) calc(var(--step-basis) * 0.75) calc(var(--space-16) * 1.25) var(--control-m);
    gap: var(--space-3); align-items: center; padding: var(--space-3) var(--space-4); border-top: var(--hairline) solid var(--divider);
  }
  .headrow { border-top: 0; font-weight: var(--ui-weight); color: var(--label); }
  .row.on { background: var(--surface-focus); }
  .row.hi { background: var(--status-remind-bg); }
  .right { text-align: right; white-space: nowrap; }
  .when { color: var(--ink-2); }
  .check { width: var(--icon-m); height: var(--icon-m); margin: 0; accent-color: var(--accent); }
  .tile { width: var(--avatar-xl); height: var(--avatar-xl); box-sizing: border-box; border-radius: var(--radius-input); display: flex; align-items: center; justify-content: center; font-weight: var(--body-strong-weight); background: var(--divider); color: var(--ink-2); }
  .tile.folder { background: var(--surface-chip); }
  .tile.pdf { background: var(--status-remind-bg); color: var(--status-remind-fg); }
  .tile.image { background: var(--avatar-green); color: var(--avatar-green-ink); }
  .tile.sheet { background: var(--avatar-teal); color: var(--avatar-teal-ink); }
  .tile.doc { background: var(--accent-tint); color: var(--accent-ink); }
  .tile.slides { background: var(--avatar-warm); color: var(--avatar-warm-ink); }
  .tile.text { background: var(--avatar-slate); color: var(--avatar-slate-ink); }
  .text { display: flex; flex-direction: column; gap: var(--space-1); min-width: 0; }
  .name { align-self: flex-start; max-width: 100%; border: var(--hairline) solid transparent; border-radius: var(--radius-input); color: var(--ink); font-weight: var(--ui-weight); text-decoration: none; overflow-wrap: anywhere; }
  .badges { display: flex; flex-wrap: wrap; gap: var(--space-1) var(--space-2); }
  .chip { display: inline-flex; align-items: center; gap: var(--space-1); min-height: var(--badge); padding: 0 var(--space-2); border-radius: var(--radius-pill); font-weight: var(--ui-weight); white-space: nowrap; }
  .chip.lock { background: var(--status-remind-bg); color: var(--status-remind-fg); }
  .row.hi .chip.lock { background: var(--surface); }
  .chip.new { background: var(--accent-tint); color: var(--accent-ink); }
  .icon-btn { width: var(--control-m); height: var(--control-m); padding: 0; display: flex; align-items: center; justify-content: center; border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: var(--ink-2); cursor: pointer; list-style: none; }
  .icon-btn::-webkit-details-marker { display: none; }
  .more { position: relative; }
  .menu { position: absolute; right: 0; top: calc(100% + var(--space-1)); z-index: 6; min-width: var(--step-basis); padding: var(--space-1); display: flex; flex-direction: column; box-shadow: var(--shadow-raised); }
  .item { display: flex; align-items: center; gap: var(--space-3); min-height: var(--control-m); padding: 0 var(--space-3); border: var(--hairline) solid transparent; border-radius: var(--radius-input); background: transparent; color: var(--ink); font: inherit; font-size: var(--small-size); text-decoration: none; text-align: left; cursor: pointer; }
  .item:hover { background: var(--ground); }
  .edit { display: flex; flex-direction: column; gap: var(--space-1); }
  .input { min-height: var(--control-m); padding: 0 var(--space-3); box-sizing: border-box; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); background: var(--surface); font: inherit; color: var(--ink); width: 100%; }
  .keys { display: flex; align-items: center; gap: var(--space-2); }
  .error { color: var(--status-error-fg); }
  .foot { margin: 0; padding: var(--space-3) var(--space-4); border-top: var(--hairline) solid var(--divider); }
  .drop {
    position: absolute; inset: var(--space-8) 0 0 0; z-index: 3; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: var(--space-3);
    padding: var(--space-6); text-align: center; border: calc(var(--hairline) * 2) dashed var(--accent); border-radius: var(--radius-card); background: var(--accent-tint); pointer-events: none;
  }
  .drop strong { color: var(--accent-ink); font-weight: var(--ui-weight); }
  .drop-mark { width: var(--space-16); height: var(--space-16); border-radius: var(--radius-card); background: var(--surface); color: var(--accent); display: flex; align-items: center; justify-content: center; box-shadow: var(--shadow-raised); }
  .ink-2 { color: var(--ink-2); }
  .tray {
    position: fixed; right: var(--space-8); bottom: var(--space-8); z-index: 6; width: min(var(--picker-width), calc(100% - var(--space-8)));
    box-sizing: border-box; display: flex; flex-direction: column; gap: var(--space-3); padding: var(--space-4) var(--space-5); box-shadow: var(--shadow-toast);
  }
  .tray-head { display: flex; align-items: center; gap: var(--space-2); }
  .tray-head h2 { margin: 0; flex: 1; font-weight: var(--body-strong-weight); }
  .up { display: flex; flex-direction: column; gap: var(--space-1); }
  .up-line { display: flex; justify-content: space-between; gap: var(--space-3); }
  .up-name { font-weight: var(--ui-weight); min-width: 0; }
  .up-state { flex: none; }
  .bar { height: var(--space-1); border-radius: var(--radius-pill); background: var(--divider); overflow: hidden; }
  .fill { display: block; height: 100%; border-radius: var(--radius-pill); background: var(--accent); }
  .fill.done { background: var(--avatar-green-ink); }
</style>
