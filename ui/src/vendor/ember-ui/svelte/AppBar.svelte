<script lang="ts">
  // The one top bar. Left to right: lead (menu, title), assistant, search, notes, alerts, then moon, name and exit door.
  // Hearth, EmberOps and Thoth all draw this same layout from en-appbar classes, so every button sits in the same place.
  import type { Snippet } from 'svelte';
  import { APPBAR_ICONS } from '../icons/appbar.mjs';
  let { cls = '', lead, search, notes, userLead, assistantHref = '', bellHref = '', unread = 0, name = '', accountHref = '', avatar, onTheme, onSignOut, assistantLabel = 'Assistant', alertsLabel = 'Alerts', themeLabel = 'Switch between the dark and daylight palettes', signOutLabel = 'Sign out' }: {
    lead?: Snippet; search?: Snippet; notes?: Snippet; userLead?: Snippet; assistantHref?: string; bellHref?: string; unread?: number; name?: string; accountHref?: string;
    avatar?: Snippet; cls?: string; onTheme?: () => void; onSignOut?: () => void; assistantLabel?: string; alertsLabel?: string; themeLabel?: string; signOutLabel?: string;
  } = $props();
  const ico = (n: string) => APPBAR_ICONS[n as keyof typeof APPBAR_ICONS];
</script>
<header class={`en-appbar ${cls}`.trim()}>
  <div class="en-appbar__lead">{@render lead?.()}</div>
  <div class="en-appbar__tools">
    {#if assistantHref}
      <a class="en-ab en-ab--assistant" href={assistantHref} aria-label={assistantLabel} title={assistantLabel}><svg class="en-ab__ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d={ico('assistant')} /></svg></a>
    {/if}
    <div class="en-appbar__search">{@render search?.()}</div>
    {@render notes?.()}
    {#if bellHref}
      <a class="en-ab en-ab--bell" href={bellHref} aria-label={unread ? `${alertsLabel}, ${unread} unread` : alertsLabel} title={alertsLabel}>
        <svg class="en-ab__ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d={ico('bell')} /></svg>
        {#if unread}<span class="en-ab__badge">{unread > 99 ? '99+' : unread}</span>{/if}
      </a>
    {/if}
  </div>
  <div class="en-appbar__user">
    {@render userLead?.()}
    <button type="button" class="en-ab en-ab--theme" onclick={onTheme} aria-label={themeLabel} title={themeLabel}><svg class="en-ab__ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d={ico('moon')} /></svg></button>
    {#if name}<a class="en-ab__who" href={accountHref || undefined}>{@render avatar?.()}{name}</a>{/if}
    <button type="button" class="en-ab en-ab--exit" onclick={onSignOut} aria-label={signOutLabel} title={signOutLabel}><svg class="en-ab__ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d={ico('exit')} /></svg></button>
  </div>
</header>
