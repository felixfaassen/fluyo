<script lang="ts" module>
  // Lucide-style line icons from the design system: 24px grid, stroke 2, round caps and joins.
  const paths = {
    inbox: ["M3 13h5l1.5 2.5h5L16 13h5", "M5 5h14l2 8v6H3v-6z"],
    updates: ["M4 6h16M4 12h16M4 18h10"],
    receipts: ["M6 3h12v18l-3-2-3 2-3-2-3 2z", "M9 8h6M9 12h6"],
    newsenders: ["M10 4a4 4 0 1 0 0 8a4 4 0 1 0 0-8z", "M3 20c1-4 4-6 7-6s6 2 7 6", "M19 8v6M16 11h6"],
    toreply: ["M12 3.5a8.5 8.5 0 1 0 0 17a8.5 8.5 0 1 0 0-17z", "M12 7.5V12l3 2"],
    keep: ["M7 3.5h10v17l-5-3.5-5 3.5z"],
    remind: ["M4 7a2 2 0 0 1 2-2h12a2 2 0 0 1 2 2v11a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2z", "M4 10h16M9 3v4M15 3v4"],
    write: ["M4 20h4L19 9l-4-4L4 16z"],
    back: ["M15 5l-7 7 7 7"],
    reply: ["M10 6L4 12l6 6", "M4 12h10a6 6 0 0 1 6 6v1"],
    send: ["M4 12l16-8-6 16-2-7z"],
    copy: ["M10 8h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2h-8a2 2 0 0 1-2-2v-8a2 2 0 0 1 2-2z", "M16 8V5a1 1 0 0 0-1-1H5a1 1 0 0 0-1 1v10a1 1 0 0 0 1 1h3"],
    attach: ["M20 11.5l-8 8a5 5 0 0 1-7-7l8.5-8.5a3.3 3.3 0 0 1 4.7 4.7L9.7 17.2a1.7 1.7 0 0 1-2.4-2.4L15 7"],
    check: ["M5 12.5l4.5 4.5L19 7.5"],
    block: ["M12 3.5a8.5 8.5 0 1 0 0 17a8.5 8.5 0 1 0 0-17z", "M6 18L18 6"],
    more: ["M5 12h.01M12 12h.01M19 12h.01"],
    wave: ["M3 9c3-3 6 3 9 0s6 3 9 0", "M3 15c3-3 6 3 9 0s6 3 9 0"],
  };
  export type IconName = keyof typeof paths;
</script>

<script lang="ts">
  let { name, class: cls = "icon" }: { name: IconName; class?: string } = $props();
</script>

<svg class={cls} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
  {#each paths[name] as d (d)}<path {d} />{/each}
</svg>
