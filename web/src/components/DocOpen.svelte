<script lang="ts">
  import { baseName, dav, personName, size, type Item } from "../lib/drive";
  import { modal } from "../lib/modal";
  import { desktopApp, desktopHref, kindInfo, officeKind, opening, rememberOnDevice, type How, type Opening, type Stage } from "../lib/opening";
  import { announce, go, nav, session } from "../lib/state.svelte";
  import { editorHref } from "../lib/opening";
  import Avatar from "./Avatar.svelte";
  import Icon from "./Icon.svelte";

  // Drive canvas row 8, the choice when opening an Office file: in the browser or in Word on this
  // computer, and remember it (choice); the file open in Word elsewhere, which the browser opens to read
  // (locked); no editor on this instance (noeditor); a type only its own program opens (cantedit); and,
  // once the desktop program was asked, what Word asks the first time (word). On a phone it is a sheet:
  // the browser or a download, remembered on this phone.
  let { item, path, stage, settings, phone = false, onclose }: {
    item: Item; path: string; stage: Stage; settings: Opening | null; phone?: boolean; onclose: () => void;
  } = $props();

  type Pick = "browser" | "desktop" | "download";
  const name = $derived(baseName(path));
  const kind = $derived(officeKind(name));
  const info = $derived(kind ? kindInfo[kind] : null);
  const other = $derived(desktopApp(name));
  const app = $derived(info?.app ?? other?.app ?? "the desktop app");
  const tile = $derived(info?.tile ?? (name.split(".").at(-1) ?? "").slice(0, 3).toUpperCase());
  const holder = $derived(item.lockedBy ? personName(item.lockedBy) : "");
  const since = $derived(item.lockedSince ? new Date(item.lockedSince).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" }) : "");
  const choice = $derived(kind && settings ? settings[kind] : null);
  const editor = $derived(!!settings?.editor);

  let launched = $state(false);
  let remember = $state(false);
  // What the dialog starts on: the person's own choice or the default where it is one, else the browser.
  const first = (): Pick => (stage === "noeditor" || stage === "cantedit" ? "desktop" : choice?.how === "desktop" ? "desktop" : "browser");
  let picked = $state<Pick>(first());

  function tag(how: How): string {
    if (!choice || choice.how !== how) return "";
    return choice.own ? "Your choice" : "The default";
  }

  // The options of each stage, as the design lists them.
  const options = $derived.by(() => {
    const opt = (key: Pick, title: string, text: string, x: { tag?: string; off?: boolean; who?: string; whoText?: string } = {}) => ({ key, title, text, ...x });
    if (stage === "locked") {
      return [
        opt("browser", "Read in the browser", `Opens here in Fluyo to read. It switches to editing by itself once ${holder} closes the file in ${app}.`, { who: item.lockedBy, whoText: `${holder}, in ${app}` }),
        opt("desktop", `Open in ${app} to read`, `${app} opens a read-only copy. Saving it gives a conflict copy beside the file, so nothing of ${holder}’s is lost.`),
        opt("download", "Edit in the browser", `Not while the file is open in ${app}: two people saving at once would overwrite each other.`, { off: true }),
      ];
    }
    if (stage === "noeditor") {
      return [
        opt("desktop", `Open in ${app} on this computer`, `${app} opens it from the drive and saves back here; each save keeps a version.`),
        opt("download", "Download a copy", "A copy on this computer. Changes to it stay on this computer until you upload it again."),
      ];
    }
    if (stage === "cantedit") {
      return [
        opt("desktop", `Open in ${app} on this computer`, `${app} opens it from the drive and saves back here, like Word does.`),
        opt("download", "Download a copy", "A copy on this computer."),
      ];
    }
    const joined = item.inBrowser && item.lockedBy ? { who: item.lockedBy, whoText: `${personName(item.lockedBy)} is in it now` } : {};
    return [
      opt("browser", "Edit in the browser", "Here in Fluyo, together with others. Every change saves itself and keeps a version.", { tag: tag("browser"), ...joined }),
      opt("desktop", `Open in ${app} on this computer`, `${app} opens it from the drive and saves back here. Others can read it while you have it open${item.inBrowser && item.lockedBy ? `; while ${personName(item.lockedBy)} edits in the browser, ${app} opens it to read` : ""}.`, { tag: tag("desktop") }),
    ];
  });

  const title = $derived(launched ? `${app} is opening ${name}` : `Open ${name}`);
  const text = $derived.by(() => {
    if (launched) return `Your computer asked ${app} to open it from the drive. While you have it open, others see that you have it open in ${app}, and they can read it.`;
    if (stage === "locked") return `${holder} has it open in ${app}${since ? ` since ${since}` : ""}. You can read it now; editing opens again once the file is closed in ${app}.`;
    if (stage === "noeditor") return `Editing in the browser is not set up here, so files open in your desktop app.`;
    if (stage === "cantedit") return `${other?.what ?? "This file"}. The browser edits Word, Excel and PowerPoint files and their OpenDocument cousins; this one opens in its own app.`;
    return "Where do you want to work on it?";
  });
  const primary = $derived(
    picked === "download" ? "Download" : picked === "desktop" ? (stage === "locked" ? `Open in ${app} to read` : `Open in ${app}`) : stage === "locked" ? "Read in the browser" : "Open in the browser",
  );

  async function keep(how: "browser" | "desktop") {
    if (!remember || !kind || !settings?.choose) return;
    try {
      await opening.set(kind, how);
      announce(`${info?.files ?? "These files"} open ${how === "browser" ? "in the browser" : `in ${app}`} from now on. Change it under Settings › Opening documents.`);
    } catch (e) {
      announce(`Not remembered. ${(e as Error).message}`);
    }
  }

  function download() {
    const a = document.createElement("a");
    a.href = dav(path);
    a.download = name;
    document.body.append(a);
    a.click();
    a.remove();
  }

  function act(e: MouseEvent) {
    if (picked === "browser") {
      e.preventDefault();
      const to = editorHref(path);
      void keep("browser");
      go(to);
      onclose();
    } else if (picked === "desktop") {
      // The link itself asks the computer to start the program; the dialog then says what happens next.
      void keep("desktop");
      launched = true;
    } else {
      e.preventDefault();
      download();
      onclose();
    }
  }

  // The phone's sheet: the browser, or a download; the browser can be remembered on this phone.
  function phoneBrowser(e: MouseEvent) {
    e.preventDefault();
    if (remember && kind) rememberOnDevice(kind);
    go(editorHref(path));
    onclose();
  }

  let box = $state<HTMLElement>();
  $effect(() => {
    const back = document.activeElement as HTMLElement | null;
    box?.querySelector<HTMLElement>("input:checked, a.primary, button.primary")?.focus();
    return () => back?.focus?.();
  });
</script>

<svelte:window onkeydown={(e) => e.key === "Escape" && (e.preventDefault(), e.stopPropagation(), onclose())} />

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="scrim" class:sheet={phone} onclick={(e) => e.target === e.currentTarget && onclose()} data-testid="doc-open">
  {#if phone}
    <div bind:this={box} role="dialog" aria-modal="true" use:modal aria-labelledby="do-h" class="panel card fade-in">
      <span class="grip" aria-hidden="true"></span>
      <div class="file">
        <span class="tile t-caption {kind ?? 'other'}" aria-hidden="true">{tile}</span>
        <span class="file-text"><h2 id="do-h" class="t-ui strong">Open {name}</h2><span class="t-small muted">{size(item.size)}{#if item.lockedBy && !item.inBrowser} · {holder} has it open in {app}{/if}</span></span>
      </div>
      {#if editor}
        <a href={editorHref(path)} onclick={phoneBrowser} class="big on press focus primary" data-testid="doc-open-browser">
          <span class="big-text"><span class="strong">{item.lockedBy && !item.inBrowser ? "Read in the browser" : "Edit in the browser"}</span>
            <span class="t-small ink-2">Here in Fluyo. Best for small changes on a phone.</span>
            {#if item.inBrowser && item.lockedBy}<span class="who t-small ink-2"><Avatar person={item.lockedBy} size="xs" />{personName(item.lockedBy)} is in it now</span>{/if}</span>
          <Icon name="next" />
        </a>
      {/if}
      <button type="button" class="big press focus" class:primary={!editor} onclick={() => { download(); onclose(); }} data-testid="doc-open-download">
        <span class="big-text"><span class="strong">Download</span><span class="t-small ink-2">Open it in {app} or another app on this phone. Changes stay on the phone until you upload them.</span></span>
      </button>
      {#if editor && kind}
        <label class="remember t-small"><input type="checkbox" bind:checked={remember} />Always edit {info?.files} in the browser on this phone</label>
      {:else if !editor}
        <p class="note t-small muted"><Icon name="alert" />Editing in the browser is not set up here.</p>
      {/if}
    </div>
  {:else}
    <div bind:this={box} role="dialog" aria-modal="true" use:modal aria-labelledby="do-h" aria-describedby="do-t" class="dialog card pop-in">
      <div class="head">
        <span class="tile t-caption {kind ?? 'other'}" aria-hidden="true">{tile}</span>
        <span class="head-text"><h2 id="do-h" class="t-display-m">{title}</h2><span id="do-t" class="ink-2 t-small">{text}</span></span>
      </div>

      {#if launched}
        <div class="hint t-small" data-testid="doc-open-signin">
          <Icon name="lock" />
          <span class="hint-text"><strong class="ink">The first time, {app} asks you to sign in to the drive</strong>
            <span>Use these, then {app} remembers them on this computer:</span>
            <dl><dt class="muted">User name</dt><dd>{session.user}</dd><dt class="muted">Password</dt><dd>an app password for this computer, never your Fluyo password</dd></dl>
            <span>Make one in a terminal with <span class="mono">fluyo app-password new</span>; it is shown once.</span></span>
        </div>
        <p class="note t-small muted"><Icon name="alert" />Nothing happened? {app} may not be installed here. Download the file instead{editor && kind ? ", or open it in the browser" : ""}.</p>
        <div class="actions">
          <a href={dav(path)} download={name} class="btn btn-l press focus">Download</a>
          {#if editor && kind}<a href={editorHref(path)} onclick={(e) => { const to = editorHref(path); nav(e, to); onclose(); }} class="btn btn-l press focus">Open in the browser</a>{/if}
          <button type="button" class="btn btn-primary btn-l press focus primary" onclick={onclose}>Done</button>
        </div>
      {:else}
        <fieldset class="opts">
          <legend class="sr">Where to open it</legend>
          {#each options as o (o.title)}
            <label class="opt" class:on={picked === o.key && !o.off} class:off={o.off}>
              <input type="radio" name="doc-open" value={o.key} bind:group={picked} disabled={o.off} />
              <span class="opt-text">
                <span class="opt-title"><span class="strong">{o.title}</span>{#if o.tag}<span class="chip t-caption">{o.tag}</span>{/if}</span>
                <span class="t-small ink-2">{o.text}</span>
                {#if o.who}<span class="who t-small ink-2"><Avatar person={o.who} size="xs" />{o.whoText}</span>{/if}
              </span>
            </label>
          {/each}
        </fieldset>
        {#if stage === "noeditor"}
          <p class="note t-small muted"><Icon name="alert" />An admin can add editing in the browser to the deployment; Admin › Documents then shows it.</p>
        {/if}
        {#if stage === "choice" && kind && settings?.choose}
          <label class="remember t-small"><input type="checkbox" bind:checked={remember} data-testid="doc-open-remember" />
            <span class="remember-text"><span class="strong">Always open {info?.files} this way</span>
              <span class="muted">Change it under <a href="/settings/documents" onclick={(e) => { nav(e, "/settings/documents"); onclose(); }}>Settings › Opening documents</a>. The ⋯ menu on a file keeps both ways.</span></span></label>
        {/if}
        <div class="actions">
          <button type="button" class="btn btn-l press focus" onclick={onclose}>Cancel</button>
          <a href={picked === "desktop" ? desktopHref(path) : picked === "browser" ? editorHref(path) : dav(path)} onclick={act} class="btn btn-primary btn-l press focus primary" data-testid="doc-open-go">{primary}</a>
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .scrim { position: fixed; inset: 0; z-index: 8; display: flex; align-items: flex-start; justify-content: center; padding: var(--space-16) var(--space-4) var(--space-8); background: var(--scrim); box-sizing: border-box; overflow: auto; }
  .scrim.sheet { align-items: flex-end; padding: 0; }
  .dialog { width: 100%; max-width: var(--today-max); box-sizing: border-box; padding: var(--space-7); display: flex; flex-direction: column; gap: var(--space-5); box-shadow: var(--shadow-dialog); }
  .panel { width: 100%; box-sizing: border-box; display: flex; flex-direction: column; gap: var(--space-3); padding: var(--space-3) var(--space-4) var(--space-7); border-radius: var(--radius-card) var(--radius-card) 0 0; box-shadow: var(--shadow-dialog); }
  .grip { align-self: center; width: var(--space-10); height: var(--space-1); border-radius: var(--radius-pill); background: var(--border-control); }
  .head { display: flex; gap: var(--space-4); align-items: flex-start; }
  .head-text { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: var(--space-1); }
  .head h2 { margin: 0; overflow-wrap: anywhere; }
  .file { display: flex; align-items: center; gap: var(--space-3); }
  .file-text { display: flex; flex-direction: column; min-width: 0; }
  .file h2 { margin: 0; overflow-wrap: anywhere; }
  .tile { width: var(--avatar-xl); height: var(--avatar-xl); flex: none; box-sizing: border-box; border-radius: var(--radius-input); display: flex; align-items: center; justify-content: center; font-weight: var(--body-strong-weight); background: var(--divider); color: var(--ink-2); }
  .tile.word { background: var(--accent-tint); color: var(--accent-ink); }
  .tile.excel { background: var(--avatar-teal); color: var(--avatar-teal-ink); }
  .tile.powerpoint { background: var(--avatar-warm); color: var(--avatar-warm-ink); }
  .opts { margin: 0; padding: 0; border: 0; display: flex; flex-direction: column; gap: var(--space-3); }
  .opt { display: flex; gap: var(--space-4); align-items: flex-start; padding: var(--space-4); border: var(--hairline) solid var(--border-control); border-radius: var(--radius-card); cursor: pointer; }
  .opt.on { border-color: var(--accent); background: var(--accent-tint); }
  .opt.off { opacity: 0.55; cursor: default; }
  .opt input, .remember input { width: var(--icon-m); height: var(--icon-m); margin: var(--space-1) 0 0; flex: none; accent-color: var(--accent); }
  .opt-text { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: var(--space-1); }
  .opt-title { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-1) var(--space-3); }
  .chip { display: inline-flex; align-items: center; min-height: var(--badge); padding: 0 var(--space-2); border-radius: var(--radius-pill); background: var(--surface-chip); color: var(--ink-2); font-weight: var(--ui-weight); white-space: nowrap; }
  .who { display: flex; align-items: center; gap: var(--space-2); }
  .hint { display: flex; gap: var(--space-3); padding: var(--space-4); border-radius: var(--radius-card); background: var(--hint); border: var(--hairline) solid var(--hint-border); color: var(--ink-2); }
  .hint-text { display: flex; flex-direction: column; gap: var(--space-2); min-width: 0; }
  .hint dl { margin: 0; display: grid; grid-template-columns: auto minmax(0, 1fr); gap: var(--space-1) var(--space-4); }
  .hint dd { margin: 0; overflow-wrap: anywhere; }
  .note { margin: 0; display: flex; gap: var(--space-2); align-items: flex-start; }
  .remember { display: flex; gap: var(--space-3); align-items: flex-start; cursor: pointer; }
  .remember-text { display: flex; flex-direction: column; }
  .actions { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: var(--space-2); }
  .big { display: flex; gap: var(--space-3); align-items: center; padding: var(--space-4); border: var(--hairline) solid var(--border-control); border-radius: var(--radius-card); background: transparent; color: var(--ink); font: inherit; text-align: left; text-decoration: none; cursor: pointer; }
  .big.on { border-color: var(--accent); background: var(--accent-tint); }
  .big-text { flex: 1; display: flex; flex-direction: column; gap: var(--space-1); }
  .strong { font-weight: var(--body-strong-weight); }
  .ink { color: var(--ink); font-weight: var(--body-strong-weight); }
  .ink-2 { color: var(--ink-2); }
  a { color: var(--accent); }
  .btn { text-decoration: none; }
</style>
