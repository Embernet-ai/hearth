<script lang="ts" module>
  // Small stroke icon set, 20 px grid. Apps add their own icons the same way; names are the contract.
  export const ICONS: Record<string, string> = {
    home: 'M3 10.5 10 4l7 6.5V17a1 1 0 0 1-1 1h-3.5v-5h-5v5H4a1 1 0 0 1-1-1z',
    check: 'M4 10.5 8 14.5 16 6',
    tasks: 'M4 5h2M4 10h2M4 15h2M9 5h7M9 10h7M9 15h7',
    calendar: 'M4 6a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1zM4 9h12M7 3v3M13 3v3',
    chat: 'M4 5a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v7a1 1 0 0 1-1 1H9l-4 3v-3a1 1 0 0 1-1-1z',
    file: 'M6 3h5l4 4v9a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1zM11 3v4h4',
    settings: 'M10 7a3 3 0 1 0 0 6 3 3 0 0 0 0-6zM10 2v2M10 16v2M2 10h2M16 10h2M4.3 4.3l1.4 1.4M14.3 14.3l1.4 1.4M4.3 15.7l1.4-1.4M14.3 5.7l1.4-1.4',
    search: 'M9 3a6 6 0 1 0 0 12A6 6 0 0 0 9 3zM14 14l3.5 3.5',
    plus: 'M10 4v12M4 10h12',
    user: 'M10 9a3.2 3.2 0 1 0 0-6.4A3.2 3.2 0 0 0 10 9zM4 17a6 6 0 0 1 12 0',
    users: 'M7.5 9a2.8 2.8 0 1 0 0-5.6A2.8 2.8 0 0 0 7.5 9zM2.5 16.5a5 5 0 0 1 10 0M13.5 8.5a2.4 2.4 0 1 0 0-4.8M14.5 11.8a4.5 4.5 0 0 1 3 4.7',
    bell: 'M5 14V9a5 5 0 0 1 10 0v5l1.5 2h-13zM8.5 17.5a1.7 1.7 0 0 0 3 0',
    grid: 'M4 4h5v5H4zM11 4h5v5h-5zM4 11h5v5H4zM11 11h5v5h-5z',
    map: 'M3 5l4-1.5 6 2 4-1.5v11l-4 1.5-6-2-4 1.5zM7 3.5v11M13 5.5v11',
    node: 'M4 4h12v5H4zM4 11h12v5H4zM7 6.5h.01M7 13.5h.01',
    chevronLeft: 'M12 4 6 10l6 6',
    chevronRight: 'M8 4l6 6-6 6',
    close: 'M5 5l10 10M15 5 5 15',
    more: 'M5 10h.01M10 10h.01M15 10h.01',
    camera: 'M3 7a1 1 0 0 1 1-1h2l1.2-2h5.6L14 6h2a1 1 0 0 1 1 1v8a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1zM10 8.5a2.8 2.8 0 1 0 0 5.6 2.8 2.8 0 0 0 0-5.6z',
    mic: 'M10 2.5a2.5 2.5 0 0 0-2.5 2.5v4.5a2.5 2.5 0 0 0 5 0V5A2.5 2.5 0 0 0 10 2.5zM5 9.5a5 5 0 0 0 10 0M10 14.5v3M7 17.5h6'
  };
</script>
<script lang="ts">
  let { name, size = 18 }: { name: string; size?: number } = $props();
</script>
<svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d={ICONS[name] ?? ''} /></svg>
