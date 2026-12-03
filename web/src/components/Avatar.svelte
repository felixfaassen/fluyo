<script lang="ts">
  import { initials, tint } from "../lib/format";

  let { person, size = "l", self = false }: { person: string; size?: "xs" | "s" | "m" | "l" | "xl"; self?: boolean } = $props();
  const tints = ["blue", "green", "warm", "teal", "slate"];
</script>

<span aria-hidden="true" class="avatar t-caption {size} {self ? 'self' : tints[tint(person)]}">{initials(person)}</span>

<style>
  .avatar {
    flex: none; display: flex; align-items: center; justify-content: center;
    border-radius: 50%; font-weight: var(--body-strong-weight); line-height: 1;
  }
  .xs { width: var(--avatar-xs); height: var(--avatar-xs); font-size: var(--caption-size); }
  .s { width: var(--avatar-s); height: var(--avatar-s); border: calc(var(--hairline) * 2) solid var(--surface); }
  .m { width: var(--avatar-m); height: var(--avatar-m); }
  .l { width: var(--avatar-l); height: var(--avatar-l); font-size: var(--small-size); }
  .xl { width: var(--avatar-xl); height: var(--avatar-xl); font-size: var(--small-size); }
  .self { background: var(--accent); color: var(--on-accent); }
  .blue { background: var(--avatar-blue); color: var(--avatar-blue-ink); }
  .green { background: var(--avatar-green); color: var(--avatar-green-ink); }
  .warm { background: var(--avatar-warm); color: var(--avatar-warm-ink); }
  .teal { background: var(--avatar-teal); color: var(--avatar-teal-ink); }
  .slate { background: var(--avatar-slate); color: var(--avatar-slate-ink); }
</style>
