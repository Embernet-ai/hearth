<script lang="ts">
  // @ts-nocheck
  // The Schedule & Time tab strip 
  import { extraTabs } from './lib';
  let { path, pg }: { path: string; pg: any } = $props();
  const tabs = [
    { label: 'Schedule', href: '/schedule' },
    { label: 'Time off', href: '/time-off' },
    { label: 'My time', href: '/time' },
  ];
  const all = $derived([...tabs, ...extraTabs(pg)]);
</script>
<nav class="tabs sched-subnav" aria-label="Schedule and Time">
  {#each all as t}<a class={path === t.href ? 'on' : ''} href={t.href} aria-current={path === t.href ? 'page' : undefined}>{t.label}{#if t.href === '/time-off' && pg?.TimeOffPending}<span class="ncount">{pg.TimeOffPending}</span>{/if}</a>{/each}
</nav>
