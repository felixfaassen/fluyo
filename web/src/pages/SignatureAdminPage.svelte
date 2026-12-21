<script lang="ts">
  import { untrack } from "svelte";
  import Icon from "../components/Icon.svelte";
  import Skeleton from "../components/Skeleton.svelte";
  import States from "../components/States.svelte";
  import { api, type ApiError, type HTMLSignature, type Signature } from "../lib/api";
  import { renderSignature, signatureFields } from "../lib/signature";
  import { announce, nav } from "../lib/state.svelte";

  // The signature for everyone, canvas rows 8 and 17: an HTML signature (blocks or HTML code) next to the
  // plain-text template that text-only mail apps get. The server refuses anyone but an admin (403),
  // renders the preview and sanitises the code.
  let s = $state<Signature | null>(null);
  let error = $state<ApiError | null>(null);
  let tab = $state<"html" | "plain">("html");
  let template = $state("");
  let html = $state<HTMLSignature>({ mode: "" });
  let saving = $state(false);
  let area = $state<HTMLTextAreaElement>();
  const full = (h: HTMLSignature): HTMLSignature => ({ mode: h.mode, colour: h.colour || "", lines: h.lines ?? [], links: h.links ?? [], code: h.code ?? "" });
  function take(v: Signature) {
    s = v;
    template = v.template;
    html = full(v.html ?? { mode: "" });
  }
  function load() {
    error = null;
    api.signature().then(take, (e) => (error = e));
  }
  $effect(() => untrack(load));
  const preview = $derived(s ? renderSignature(template, { name: s.name || s.accountName, role: s.role, phone: s.phone, email: s.email, booking: s.booking ?? "" }) : "");

  // The HTML preview comes from the server, as it would be sent, for the person picked under As.
  let person = $state("");
  let shown = $state("");
  let removed = $state<string[]>([]);
  let previewError = $state("");
  $effect(() => {
    const h = $state.snapshot(html), p = person;
    if (!s || !h.mode) return;
    const ctl = new AbortController();
    const t = setTimeout(() => {
      api.previewSignatureHtml(h, p, ctl.signal).then(
        (r) => { shown = r.signatureHtml; removed = r.removed; previewError = ""; },
        (e: ApiError) => { if (!ctl.signal.aborted) previewError = e.message; },
      );
    }, 300);
    return () => { clearTimeout(t); ctl.abort(); };
  });

  // Puts {field} where the cursor is: in the plain template, the code, or the line last typed in.
  let lineAt = $state(0);
  let code = $state<HTMLTextAreaElement>();
  function insert(f: string) {
    if (tab === "plain") template = put(area, template, f);
    else if (html.mode === "code") html.code = put(code, html.code ?? "", f);
    else if (html.lines?.length) html.lines[lineAt].text += `{${f}}`;
  }
  function put(el: HTMLTextAreaElement | undefined, v: string, f: string) {
    const at = el?.selectionStart ?? v.length;
    requestAnimationFrame(() => { el?.focus(); el?.setSelectionRange(at + f.length + 2, at + f.length + 2); });
    return `${v.slice(0, at)}{${f}}${v.slice(el?.selectionEnd ?? at)}`;
  }

  // No HTML yet: start from the plain text, its first line the bold name line, or from one name line.
  function start(fromPlain: boolean) {
    const lines = fromPlain ? template.split("\n").map((t) => t.trim()).filter(Boolean).slice(0, 8) : ["{name}"];
    html = full({ mode: "blocks", lines: lines.map((text, i) => ({ text, bold: i === 0 })) });
  }
  // HTML code starts from the blocks, without styles, so the admin adds their own.
  function mode(m: "blocks" | "code") {
    if (m === "code" && !html.code) {
      const esc = (t: string) => t.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/"/g, "&quot;");
      const rows = (html.lines ?? []).map((l) => (l.bold ? `<b>${esc(l.text)}</b>` : esc(l.text)));
      const links = (html.links ?? []).map((k) => `<a href="${esc(k.url)}">${esc(k.text)}</a>`).join(" ");
      html.code = [s?.logo ? `<img src="{logo}" width="56" height="56" alt="">` : "", ...rows, links].filter(Boolean).join("<br>\n");
    }
    html.mode = m;
  }

  // The logo goes up on its own: the server checks its type by content and its size.
  let file = $state<HTMLInputElement>();
  let logoError = $state<{ name: string; why: string } | null>(null);
  async function upload() {
    const f = file?.files?.[0];
    if (!f) return;
    logoError = null;
    try {
      const v = await api.signatureLogo(f);
      s = v;
      announce("The logo is added.");
    } catch (err) {
      logoError = { name: f.name, why: (err as ApiError).message };
    } finally {
      if (file) file.value = "";
    }
  }
  async function removeLogo() {
    try {
      s = await api.deleteSignatureLogo();
      announce("The logo is removed.");
    } catch (err) {
      error = err as ApiError;
    }
  }

  let savedRemoved = $state<string[]>([]);
  async function save() {
    saving = true;
    error = null;
    try {
      if (tab === "plain") {
        take(await api.signatureTemplate(template));
      } else {
        const v = await api.signatureHtml($state.snapshot(html));
        take(v);
        savedRemoved = v.removed ?? [];
      }
      announce("The signature for everyone is saved.");
    } catch (err) {
      error = err as ApiError;
    } finally {
      saving = false;
    }
  }
  const label = (f: string) => (f === "booking" ? "Booking link" : f[0].toUpperCase() + f.slice(1));
  const kb = (n: number) => `${Math.ceil(n / 1024)} KB`;
  const first = (n: string) => n.split(" ")[0];
  const asName = $derived(person || s?.name || s?.accountName || "");
</script>

<div class="column wide">
  <nav aria-label="Breadcrumb" class="t-small muted"><a href="/settings/signature" onclick={(e) => nav(e, "/settings/signature")} class="focus">Settings</a> · Signature for everyone</nav>
  <header class="head">
    <div class="title">
      <h1 class="t-display-xl page-title">Signature</h1>
      <p class="muted">One signature for everyone. Fluyo adds it when mail is sent, from the web, the command line and Alma.</p>
    </div>
    {#if s?.admin}<button type="button" class="btn btn-primary btn-l press focus" disabled={saving} onclick={save}><Icon name="check" />{saving ? "Saving" : "Save for everyone"}</button>{/if}
  </header>

  {#if error && !s}
    <States title="The signature did not load" text="Fluyo could not reach the server. Try again in a moment." {error} onretry={load} action="Back to Inbox" href="/" />
  {:else if !s}
    <Skeleton label="Loading the signature" />
  {:else if !s.admin}
    <States title="Only an admin can change this" text="Ask the person who runs Fluyo for your organisation. Your own details are on Your signature." action="Your signature" href="/settings/signature" />
  {:else}
    <div class="tabs-wrap">
      <div role="tablist" aria-label="Which signature" class="tabs">
        <button type="button" role="tab" aria-selected={tab === "html"} class="tab press focus" onclick={() => (tab = "html")}>HTML</button>
        <button type="button" role="tab" aria-selected={tab === "plain"} class="tab press focus" onclick={() => (tab = "plain")}>Plain text</button>
      </div>
      <p class="muted t-small">{tab === "plain" ? "Text-only mail apps get this one." : html.mode ? "Mail goes out with both: mail apps that show HTML get this one, text-only apps the plain text." : "Mail goes out with the plain-text signature until you add an HTML one."}</p>
    </div>

    {#if tab === "plain"}
      <div class="two">
        <section aria-labelledby="tpl-h" class="card box">
          <div><h2 id="tpl-h" class="t-ui strong"><label for="tpl">Template</label></h2><p class="muted t-small">Plain text. A field in braces fills in from each person's details.</p></div>
          <textarea id="tpl" rows="6" class="tpl mono focus" bind:value={template} bind:this={area} data-testid="signature-template"></textarea>
          <div class="insert"><span class="muted t-small">Insert a field</span>
            {#each signatureFields as f (f)}<button type="button" class="btn btn-ghost btn-s press focus chip" onclick={() => insert(f)}>{label(f)}</button>{/each}
          </div>
          <p class="note muted t-small">A line with an empty field is left out, so give a field someone may not have a line of its own. New messages, replies and forwards all get the signature, once.</p>
          {#if error}<p class="error t-small" role="alert">Not saved. {error.message}</p>{/if}
        </section>
        <section aria-labelledby="prev-h" class="card box">
          <h2 id="prev-h" class="t-ui strong">Preview, with your details</h2>
          <div class="mail">
            <span>Hi Ruben,</span>
            <span>The agenda follows on Thursday morning.</span>
            {#if preview}<span class="sig t-small" data-testid="signature-preview">{preview}</span>{/if}
          </div>
          <p class="muted t-small">The preview fills in as you type. It is sent as plain text under the usual “-- ” line.</p>
        </section>
      </div>
    {:else}
      <div class="two">
        <section aria-labelledby="html-h" class="card box">
          {#if !html.mode}
            <div class="none">
              <h2 id="html-h" class="t-ui strong">No HTML signature yet</h2>
              <p class="ink-2">Mail goes out with the plain-text signature for now. An HTML signature adds your logo, the house colour and links; text-only mail apps keep getting the plain one.</p>
              <div class="actions">
                <button type="button" class="btn btn-primary btn-l press focus" onclick={() => start(true)}>Start from the plain-text signature</button>
                <button type="button" class="btn btn-ghost btn-l press focus" onclick={() => start(false)}>Start empty</button>
              </div>
              <p class="muted t-small">Starting from the plain text turns each of its lines into a line here, fields and all.</p>
            </div>
          {:else}
            <div class="row">
              <div><h2 id="html-h" class="t-ui strong">Template</h2><p class="muted t-small">A field in braces fills in from each person's details.</p></div>
              <div role="group" aria-label="Write it with" class="seg">
                <button type="button" aria-pressed={html.mode === "blocks"} class="press focus" onclick={() => mode("blocks")}>Blocks</button>
                <button type="button" aria-pressed={html.mode === "code"} class="press focus" onclick={() => mode("code")}>HTML code</button>
              </div>
            </div>

            <div class="group">
              <span class="lbl t-small">Logo</span>
              <input type="file" accept="image/png,image/jpeg,image/gif" class="sr" bind:this={file} onchange={upload} aria-label="Upload a logo" data-testid="logo-file" />
              {#if logoError}
                <div class="bad t-small" role="alert">
                  <span class="flex"><Icon name="alert" /><span><b>{logoError.name} is not added.</b> {logoError.why}</span></span>
                  <span class="actions"><button type="button" class="btn btn-s press focus" onclick={() => file?.click()}>Choose another file</button><span>The current logo stays until you pick one that fits.</span></span>
                </div>
              {/if}
              {#if s.logo}
                <div class="logo">
                  <img src={s.logo.url} alt="The logo" width="48" height="48" />
                  <span class="grow"><span>Logo</span><span class="muted t-small">{kb(s.logo.size)} · {s.logo.type.replace("image/", "").toUpperCase()}</span></span>
                  <button type="button" class="btn btn-s press focus" onclick={() => file?.click()}>Replace</button>
                  <button type="button" class="btn btn-ghost btn-s press focus" onclick={removeLogo}>Remove</button>
                </div>
              {:else if !logoError}
                <div><button type="button" class="btn btn-s press focus" onclick={() => file?.click()}><Icon name="image" />Upload a logo</button></div>
              {/if}
              <span class="muted t-small">PNG, JPG or GIF, up to 1 MB. Shown at 56 × 56 px; upload 112 px or more and it stays sharp on bright screens. Fluyo puts it inside each mail, so it shows without “load images”.</span>
            </div>

            {#if html.mode === "blocks"}
              <div class="group">
                <label for="sig-colour" class="lbl t-small">House colour</label>
                <div class="flex">
                  <span class="swatch" aria-hidden="true" style:background={/^#[0-9a-f]{6}$/i.test(html.colour ?? "") ? html.colour : "var(--accent)"}></span>
                  <input id="sig-colour" type="text" maxlength="7" placeholder="Fluyo's green" bind:value={html.colour} class="input mono focus colour" />
                  <span class="muted t-small">For the name, the line beside the logo and links.</span>
                </div>
              </div>

              <div class="group">
                <span class="lbl t-small">Lines</span>
                <ol class="list">
                  {#each html.lines ?? [] as l, i (i)}
                    <li class="flex">
                      <label for="line-{i}" class="sr">Line {i + 1}</label>
                      <input id="line-{i}" type="text" maxlength="200" bind:value={l.text} onfocus={() => (lineAt = i)} class="input focus grow" class:bold={l.bold} />
                      <button type="button" aria-pressed={!!l.bold} class="btn btn-s press focus chip" onclick={() => (l.bold = !l.bold)}>{l.bold ? "Bold, house colour" : "Regular"}</button>
                      <button type="button" aria-label="Remove line {i + 1}" class="icon press focus" onclick={() => html.lines?.splice(i, 1)}><Icon name="close" /></button>
                    </li>
                  {/each}
                </ol>
                <div class="insert"><span class="muted t-small">Insert a field</span>
                  {#each signatureFields as f (f)}<button type="button" class="btn btn-s press focus chip" onclick={() => insert(f)}>{label(f)}</button>{/each}
                  {#if (html.lines?.length ?? 0) < 8}<button type="button" class="btn btn-ghost btn-s press focus" onclick={() => { html.lines?.push({ text: "" }); lineAt = (html.lines?.length ?? 1) - 1; }}>Add a line</button>{/if}
                </div>
              </div>

              <div class="group">
                <span class="lbl t-small">Links</span>
                <ul class="list">
                  {#each html.links ?? [] as k, i (i)}
                    <li class="link">
                      <label class="contents"><span class="sr">Link text</span><input type="text" maxlength="100" bind:value={k.text} class="input focus" /></label>
                      <label class="contents"><span class="sr">Address for {k.text || `link ${i + 1}`}</span><input type="url" maxlength="500" bind:value={k.url} placeholder="https://" class="input focus" /></label>
                      <button type="button" aria-label="Remove the link {k.text}" class="icon press focus" onclick={() => html.links?.splice(i, 1)}><Icon name="close" /></button>
                    </li>
                  {/each}
                </ul>
                {#if (html.links?.length ?? 0) < 6}<div><button type="button" class="btn btn-ghost btn-s press focus" onclick={() => html.links?.push({ text: "", url: "" })}>Add a link</button></div>{/if}
              </div>
            {:else}
              <div class="group">
                <label for="sig-html" class="sr">HTML</label>
                <textarea id="sig-html" rows="16" class="tpl mono focus code" maxlength="8000" bind:value={html.code} bind:this={code} data-testid="signature-code"></textarea>
                <div class="insert"><span class="muted t-small">Insert</span>
                  {#each [...signatureFields, "logo"] as f (f)}<button type="button" class="btn btn-s press focus chip" onclick={() => insert(f)}>{label(f)}</button>{/each}
                </div>
                {#if removed.length || savedRemoved.length}
                  <p class="quiet t-small" role="status"><Icon name="alert" /><span>Fluyo leaves out {(removed.length ? removed : savedRemoved).join(", ")} when it saves. Mail apps block these, so nothing changes for the people you write to.</span></p>
                {/if}
              </div>
            {/if}

            <p class="note muted t-small">{html.mode === "code"
              ? "A line with an empty field is left out, as in the plain text: end a line with <br>. Fluyo keeps tables, links, inline styles and pictures on https or in the code, and puts a copy of each picture inside every mail. It removes scripts, forms, style sheets and outside fonts."
              : "An empty field takes its dot or comma with it; a line whose fields are all empty is left out. New messages, replies and forwards all get the signature, once."}</p>
            <button type="button" class="btn btn-ghost btn-s press focus remove" onclick={() => (html = full({ mode: "" }))}>Remove the HTML signature</button>
          {/if}
          {#if error}<p class="error t-small" role="alert">Not saved. {error.message}</p>{/if}
        </section>

        <section aria-labelledby="hprev-h" class="card box">
          <div class="row"><h2 id="hprev-h" class="t-ui strong">Preview</h2>
            {#if html.mode}
              <label class="as t-small">As<select bind:value={person} class="input focus">
                <option value="">You</option>
                {#each s.people ?? [] as p (p)}<option value={p}>{p}</option>{/each}
              </select></label>
            {/if}
          </div>
          {#if !html.mode}
            <div class="mail">
              <span>Hi Ruben,</span><span>The agenda follows on Thursday morning.</span>
              {#if preview}<span class="sig t-small">{preview}</span>{/if}
            </div>
            <p class="muted t-small">This is what goes out now: the plain-text signature, for everyone.</p>
          {:else}
            <div class="mail">
              <span>Hi Ruben,</span><span>The agenda follows on Thursday morning.</span><span>{first(asName)}</span>
              <!-- eslint-disable-next-line svelte/no-at-html-tags -- the server sanitised the signature (#80): safe tags, checked links, no scripts -->
              <div class="sig html mode-light" data-testid="signature-html-preview">{@html shown}</div>
            </div>
            {#if previewError}<p class="error t-small" role="alert">{previewError}</p>{/if}
            <div class="group">
              <h3 class="lbl t-small">In the recipient's mail app</h3>
              <div class="client mode-light" aria-label="How the mail looks to Ruben de Wit">
                <div class="client-head t-small"><b>{asName}</b><span class="muted">to Ruben de Wit · 09:41</span><b class="subject">Agenda Thursday</b></div>
                <div class="client-body">
                  <span>Hi Ruben,<br />The agenda follows on Thursday morning.<br />{first(asName)}</span>
                  <span class="muted">--</span>
                  <!-- eslint-disable-next-line svelte/no-at-html-tags -- the server sanitised the signature (#80): safe tags, checked links, no scripts -->
                  <div class="html">{@html shown}</div>
                </div>
              </div>
              <p class="muted t-small">Drawn the way most mail apps show it. The logo is part of the mail, so it shows straight away.</p>
            </div>
            <details class="plain t-small"><summary class="focus">Text-only mail apps get the plain-text signature</summary>
              <p class="sig">{preview || "No plain-text signature is set, so text-only mail apps get none."}</p></details>
          {/if}
        </section>
      </div>
    {/if}
    <p class="muted t-small">Only Fluyo admins can change this. Every change is in your audit log.</p>
  {/if}
</div>

<style>
  .wide { max-width: var(--decide-max); }
  .head { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: var(--space-4) var(--space-5); }
  .title { display: flex; flex-direction: column; gap: var(--space-1); flex: 1 1 var(--header-text-basis); min-width: 0; }
  .two { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(var(--decide-col-min), 100%), 1fr)); gap: var(--space-4); align-items: start; }
  .box { display: flex; flex-direction: column; gap: var(--space-5); padding: var(--space-5); min-width: 0; }
  .strong { margin: 0; font-weight: var(--ui-weight); }
  .tabs-wrap { display: flex; flex-direction: column; gap: var(--space-2); }
  .tabs { align-self: flex-start; display: inline-flex; gap: var(--space-1); padding: var(--space-1); border-radius: var(--radius-pill); background: var(--surface-chip); }
  .tab {
    min-height: var(--control-m); padding: 0 var(--space-4); border: var(--hairline) solid transparent; border-radius: var(--radius-pill);
    background: transparent; font: inherit; font-size: var(--small-size); font-weight: var(--ui-weight); color: var(--ink-2); cursor: pointer;
  }
  .tab[aria-selected="true"] { background: var(--surface); box-shadow: var(--shadow-raised); color: var(--ink); }
  .row { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-3); }
  .seg { display: inline-flex; gap: var(--space-1); padding: var(--space-1); border-radius: var(--radius-pill); border: var(--hairline) solid var(--border-control); }
  .seg button {
    min-height: var(--control-s); padding: 0 var(--space-3); border: var(--hairline) solid transparent; border-radius: var(--radius-pill);
    background: transparent; font: inherit; font-size: var(--small-size); font-weight: var(--ui-weight); color: var(--ink-2); cursor: pointer;
  }
  .seg button[aria-pressed="true"] { background: var(--ink); color: var(--surface); }
  .group { display: flex; flex-direction: column; gap: var(--space-2); }
  .lbl { margin: 0; font-weight: var(--ui-weight); color: var(--label); }
  .flex { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .grow { flex: 1 1 auto; min-width: 0; display: flex; flex-direction: column; }
  .none { display: flex; flex-direction: column; align-items: flex-start; gap: var(--space-4); }
  .ink-2 { color: var(--ink-2); }
  .actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-3); }
  .logo { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); padding: var(--space-3); border-radius: var(--radius-input); border: var(--hairline) solid var(--border-control); }
  .logo img { border-radius: var(--radius-input); object-fit: contain; }
  .bad {
    display: flex; flex-direction: column; gap: var(--space-3); padding: var(--space-4); border-radius: var(--radius-input);
    border: var(--hairline) dashed var(--status-error-border); background: var(--status-error-bg); color: var(--status-error-fg);
  }
  .bad .flex { flex-wrap: nowrap; align-items: flex-start; }
  .swatch { width: var(--control-l); height: var(--control-l); border-radius: var(--radius-pill); box-shadow: inset 0 0 0 var(--hairline) var(--border); }
  .input {
    min-height: var(--control-l); padding: 0 var(--space-3); box-sizing: border-box;
    border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input);
    background: var(--surface); font: inherit; font-size: var(--small-size); color: var(--ink);
  }
  .colour { width: calc(var(--control-l) * 3); }
  .bold { font-weight: var(--body-strong-weight); }
  .list { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: var(--space-2); }
  .list .flex { flex-wrap: nowrap; }
  .link { display: grid; grid-template-columns: minmax(0, 2fr) minmax(0, 3fr) var(--control-s); align-items: center; gap: var(--space-2); }
  .contents { display: contents; }
  .icon {
    flex: none; width: var(--control-s); height: var(--control-s); padding: 0; display: flex; align-items: center; justify-content: center;
    border: var(--hairline) solid transparent; border-radius: var(--radius-pill); background: transparent; color: var(--muted); cursor: pointer;
  }
  .tpl {
    width: 100%; box-sizing: border-box; padding: var(--space-3); resize: vertical; line-height: 1.7;
    border: var(--hairline) solid var(--border-control); border-radius: var(--radius-input); background: var(--surface); color: var(--ink);
  }
  .code { white-space: pre; line-height: 1.65; }
  .insert { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .chip { flex: none; border: var(--hairline) solid var(--border-control); border-radius: var(--radius-pill); }
  .quiet { margin: 0; display: flex; align-items: flex-start; gap: var(--space-2); padding: var(--space-3); border-radius: var(--radius-input); background: var(--ground); color: var(--ink-2); }
  .note { padding-top: var(--space-3); border-top: var(--hairline) solid var(--divider); }
  .remove { align-self: flex-start; }
  .as { display: inline-flex; align-items: center; gap: var(--space-2); color: var(--ink-2); }
  .mail { display: flex; flex-direction: column; gap: var(--space-3); padding: var(--space-5); border-radius: var(--radius-input); background: var(--ground); }
  .sig { padding-top: var(--space-3); border-top: var(--hairline) dashed var(--border-dashed); color: var(--ink-2); white-space: pre-line; }
  .sig.html { white-space: normal; padding: var(--space-2) var(--space-3); border-radius: var(--radius-input); background: var(--surface); color: var(--ink); }
  .html { overflow-x: auto; }
  .client { display: flex; flex-direction: column; border-radius: var(--radius-input); border: var(--hairline) solid var(--border); overflow: hidden; background: var(--surface); color: var(--ink); }
  .client-head { display: flex; flex-wrap: wrap; gap: var(--space-1) var(--space-3); padding: var(--space-3) var(--space-4); border-bottom: var(--hairline) solid var(--divider); background: var(--ground); }
  .subject { flex-basis: 100%; }
  .client-body { display: flex; flex-direction: column; gap: var(--space-3); padding: var(--space-4); }
  .plain { border-radius: var(--radius-input); background: var(--ground); color: var(--ink-2); }
  .plain summary { min-height: var(--control-l); display: flex; align-items: center; padding: 0 var(--space-3); cursor: pointer; font-weight: var(--ui-weight); }
  .plain .sig { margin: 0 var(--space-3) var(--space-3); }
  .error { margin: 0; color: var(--status-error-fg); }
  a { color: var(--ink-2); }
  p { margin: 0; }
</style>
