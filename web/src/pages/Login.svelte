<script lang="ts">
  import Icon from "../components/Icon.svelte";

  // The server sends the browser back here with ?error= when the sign-in did not finish.
  let { reason }: { reason: string } = $props();
  const messages: Record<string, string> = {
    denied: "Signing in did not finish. Try again, and check your name and password on the next page.",
    expired: "That sign-in took too long or was opened in another window. Start again here.",
    unavailable: "Fluyo could not reach the sign-in service. Your mail is safe. Try again in a moment.",
  };
  const message = $derived(reason ? (messages[reason] ?? messages.denied) : "");
</script>

<main class="login">
  <div class="panel card">
    <span class="wordmark t-display-m"><Icon name="wave" class="icon-l" />fluyo</span>
    <p class="muted">Sign in with your Fluyo account.</p>
    {#if message}<p class="notice" role="alert">{message}</p>{/if}
    <a href="/auth/login" class="btn btn-primary btn-l press focus">Sign in</a>
  </div>
</main>

<style>
  .login { min-height: 100vh; display: flex; align-items: center; justify-content: center; padding: var(--space-4); }
  .panel { width: 100%; max-width: calc(var(--page-basis) * 0.75); padding: var(--space-10) var(--space-8); display: flex; flex-direction: column; gap: var(--space-4); align-items: center; text-align: center; }
  .wordmark { display: flex; align-items: center; gap: var(--space-2); }
  .wordmark :global(svg) { color: var(--accent); }
  .notice { padding: var(--space-3) var(--space-4); border-radius: var(--radius-input); background: var(--hint); border: var(--hairline) solid var(--hint-border); color: var(--ink-2); }
</style>
