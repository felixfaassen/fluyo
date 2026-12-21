<script lang="ts" module>
  // Lucide-style line icons from the design system: 24px grid, stroke 2, round caps and joins.
  // The one filled shape: the right half of the contrast icon.
  const half = "M12 3a9 9 0 0 1 0 18z";
  const paths = {
    inbox: ["M3 13h5l1.5 2.5h5L16 13h5", "M5 5h14l2 8v6H3v-6z"],
    updates: ["M4 6h16M4 12h16M4 18h10"],
    receipts: ["M6 3h12v18l-3-2-3 2-3-2-3 2z", "M9 8h6M9 12h6"],
    newsenders: ["M10 4a4 4 0 1 0 0 8a4 4 0 1 0 0-8z", "M3 20c1-4 4-6 7-6s6 2 7 6", "M19 8v6M16 11h6"],
    toreply: ["M12 3.5a8.5 8.5 0 1 0 0 17a8.5 8.5 0 1 0 0-17z", "M12 7.5V12l3 2"],
    keep: ["M7 3.5h10v17l-5-3.5-5 3.5z"],
    remind: ["M4 7a2 2 0 0 1 2-2h12a2 2 0 0 1 2 2v11a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2z", "M4 10h16M9 3v4M15 3v4"],
    write: ["M4 20h4L19 9l-4-4L4 16z"],
    drafts: ["M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h4", "M14 3v5h5", "M19 8L14 3", "M19 8v3", "M13 21h2.5l5-5-2.5-2.5-5 5z"],
    back: ["M15 5l-7 7 7 7"],
    reply: ["M10 6L4 12l6 6", "M4 12h10a6 6 0 0 1 6 6v1"],
    send: ["M4 12l16-8-6 16-2-7z"],
    copy: ["M10 8h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2h-8a2 2 0 0 1-2-2v-8a2 2 0 0 1 2-2z", "M16 8V5a1 1 0 0 0-1-1H5a1 1 0 0 0-1 1v10a1 1 0 0 0 1 1h3"],
    download: ["M12 4v11", "M7 10.5l5 5 5-5", "M5 20h14"],
    attach: ["M20 11.5l-8 8a5 5 0 0 1-7-7l8.5-8.5a3.3 3.3 0 0 1 4.7 4.7L9.7 17.2a1.7 1.7 0 0 1-2.4-2.4L15 7"],
    check: ["M5 12.5l4.5 4.5L19 7.5"],
    block: ["M12 3.5a8.5 8.5 0 1 0 0 17a8.5 8.5 0 1 0 0-17z", "M6 18L18 6"],
    more: ["M5 12h.01M12 12h.01M19 12h.01"],
    archive: ["M4.5 4h15A1.5 1.5 0 0 1 21 5.5v2A1.5 1.5 0 0 1 19.5 9h-15A1.5 1.5 0 0 1 3 7.5v-2A1.5 1.5 0 0 1 4.5 4z", "M5 9v9.5A1.5 1.5 0 0 0 6.5 20h11a1.5 1.5 0 0 0 1.5-1.5V9", "M10 13h4"],
    trash: ["M4 7h16", "M10 11v6", "M14 11v6", "M6 7l1 12a2 2 0 0 0 2 2h6a2 2 0 0 0 2-2l1-12", "M9 7V4h6v3"],
    folder: ["M3 7a2 2 0 0 1 2-2h4l2 2.5h8a2 2 0 0 1 2 2V17a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"],
    unread: ["M5 5h14a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2z", "M3 7.5l9 6 9-6"],
    spam: ["M8.2 3h7.6L21 8.2v7.6L15.8 21H8.2L3 15.8V8.2z", "M12 8v4.5", "M12 16h.01"],
    forward: ["M15 14l5-5-5-5", "M20 9H9.5a5.5 5.5 0 0 0 0 11H13"],
    restore: ["M9 14L4 9l5-5", "M4 9h10.5a5.5 5.5 0 0 1 0 11H11"],
    close: ["M6 6l12 12M18 6L6 18"],
    image: ["M5 4h14a1 1 0 0 1 1 1v14a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1z", "M4 16l5-5 4 4 2-2 5 5", "M15.5 8.5h.01"],
    external: ["M7 17L17 7", "M8 7h9v9"],
    alert: ["M12 3a9 9 0 1 0 0 18a9 9 0 1 0 0-18z", "M12 7.5v5.5", "M12 16.5h.01"],
    search: ["M11 4a7 7 0 1 0 0 14a7 7 0 1 0 0-14z", "M20 20l-4.2-4.2"],
    down: ["M6 9l6 6 6-6"],
    list: ["M8 6h12M8 12h12M8 18h12M4 6h.01M4 12h.01M4 18h.01"],
    book: ["M3 5.5c3-1 6-1 9 1.5 3-2.5 6-2.5 9-1.5v13c-3-1-6-1-9 1.5-3-2.5-6-2.5-9-1.5z", "M12 7v13"],
    wave: ["M3 9c3-3 6 3 9 0s6 3 9 0", "M3 15c3-3 6 3 9 0s6 3 9 0"],
    contrast: ["M12 3a9 9 0 1 0 0 18a9 9 0 1 0 0-18z", half],
    sun: ["M12 8a4 4 0 1 0 0 8a4 4 0 1 0 0-8z", "M12 2.5v2M12 19.5v2M4.6 4.6l1.4 1.4M18 18l1.4 1.4M2.5 12h2M19.5 12h2M4.6 19.4L6 18M18 6l1.4-1.4"],
    moon: ["M20 14.5A8.5 8.5 0 1 1 9.5 4a6.5 6.5 0 0 0 10.5 10.5z"],
    monitor: ["M5 4h14a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2z", "M8 20h8M12 16v4"],
    calendar: ["M6 5h12a2 2 0 0 1 2 2v11a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2z", "M4 10h16M9 3v4M15 3v4", "M8 14h3"],
    contacts: ["M9 5.5a3.5 3.5 0 1 0 0 7a3.5 3.5 0 1 0 0-7z", "M3 19c.8-3.2 3.2-5 6-5s5.2 1.8 6 5", "M16 5.5a3.5 3.5 0 0 1 0 7M18 14.5c1.6.7 2.6 2.2 3 4.5"],
    plus: ["M12 5v14M5 12h14"],
    next: ["M9 6l6 6-6 6"],
    prev: ["M15 6l-6 6 6 6"],
    admin: ["M12 3l7.5 3v5.5c0 4.5-3.2 8.2-7.5 9.5-4.3-1.3-7.5-5-7.5-9.5V6z", "M9 12l2 2 4-4"],
    link: ["M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1", "M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1"],
    signature: ["M3 17c2-4 4-9 6-9s-1 9 2 9 3-5 5-5 1 4 5 4"],
    lock: ["M7 11h10a2 2 0 0 1 2 2v6a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2v-6a2 2 0 0 1 2-2z", "M8 11V8a4 4 0 0 1 8 0v3"],
    clock: ["M12 3.5a8.5 8.5 0 1 0 0 17a8.5 8.5 0 1 0 0-17z", "M12 7.5V12l3 2"],
    pin: ["M12 21C12 21 5.5 15.4 5.5 10a6.5 6.5 0 0 1 13 0c0 5.4-6.5 11-6.5 11z", "M12 7.7a2.3 2.3 0 1 0 0 4.6a2.3 2.3 0 1 0 0-4.6z"],
    text: ["M4 6h16M4 12h16M4 18h10"],
    phone: ["M5 4h3l2 5-2.5 1.5a11 11 0 0 0 6 6L15 14l5 2v3a2 2 0 0 1-2 2A16 16 0 0 1 3 6a2 2 0 0 1 2-2z"],
    mail: ["M5 5h14a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2z", "M3 7.5l9 6 9-6"],
  };
  export type IconName = keyof typeof paths;
</script>

<script lang="ts">
  let { name, class: cls = "icon" }: { name: IconName; class?: string } = $props();
</script>

<svg class={cls} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
  {#each paths[name] as d (d)}<path {d} fill={d === half ? "currentColor" : undefined} />{/each}
</svg>
