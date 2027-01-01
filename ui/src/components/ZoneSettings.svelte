<script lang="ts">
  // Your time zone: the clock every reminder, event and due time in Hearth is read in. It was taken from this device the first time you
  // signed in; pick another here and it is yours until you change it, whichever device you sign in on. The server's address for it
  // is internal/web/zonepage.go; the page names the zone on every render and lib/userzone.ts applies it.
  import { setZone, deviceZone, zone } from '../lib/userzone';

  type State = { zone: string; source: string; set: boolean; company: string };

  let { pg }: { pg?: any } = $props();
  // svelte-ignore state_referenced_locally
  let zs = $state<State>({ zone: pg?.Zone || '', source: pg?.ZoneSource || '', set: !!pg?.ZoneSource, company: '' });
  // svelte-ignore state_referenced_locally
  let pick = $state(pg?.Zone || zone());
  let problem = $state('');
  let notice = $state('');
  let busy = $state(false);
  let now = $state(Date.now());

  const device = deviceZone();
  const names = (() => {
    try { return (Intl as any).supportedValuesOf('timeZone') as string[]; } catch { return ['America/New_York', 'America/Chicago', 'America/Denver', 'America/Phoenix', 'America/Los_Angeles', 'America/Mexico_City', 'America/Argentina/Buenos_Aires', 'Europe/London', 'UTC']; }
  })();

  $effect(() => {
    const t = setInterval(() => (now = Date.now()), 15000);
    return () => clearInterval(t);
  });

  const clockIn = (tz: string) => {
    try { return new Intl.DateTimeFormat('en-GB', { timeZone: tz, weekday: 'short', hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZoneName: 'short' }).format(new Date(now)); } catch { return ''; }
  };
  const valid = (tz: string) => { try { new Intl.DateTimeFormat('en', { timeZone: tz }); return tz.trim() !== ''; } catch { return false; } };
  const where = $derived(
    zs.source === 'chosen' ? 'You chose this zone.' : zs.source === 'device' ? 'Hearth took this from the device you first signed in on.' : 'Nothing has named your zone yet, so Hearth reads the company clock.',
  );

  async function save(tz: string) {
    problem = ''; notice = '';
    if (!valid(tz)) { problem = 'Pick a time zone from the list, for example America/Mexico_City.'; return; }
    busy = true;
    try {
      const res = await fetch('/settings/timezone', { method: 'POST', headers: { 'Content-Type': 'application/json', Accept: 'application/json' }, credentials: 'same-origin', body: JSON.stringify({ zone: tz.trim(), source: 'chosen' }) });
      const data = await res.json();
      if (!res.ok) throw new Error(data.error || `The server answered ${res.status}.`);
      zs = data; pick = data.zone; setZone(data.zone);
      notice = 'Saved. Every time you see in Hearth now reads on the ' + data.zone + ' clock.';
      window.dispatchEvent(new Event('hearth:refresh'));
    } catch (e) {
      problem = e instanceof Error ? e.message : 'Could not save your time zone.';
    } finally { busy = false; }
  }
</script>

<div class="zonesettings">
  <p class="muted small">{where}</p>
  <div class="fields">
    <label for="zone-pick">Time zone</label>
    <input id="zone-pick" name="zone" list="zone-names" bind:value={pick} autocomplete="off" spellcheck="false" placeholder="America/Mexico_City" />
    <datalist id="zone-names">{#each names as n (n)}<option value={n}></option>{/each}</datalist>
    <div class="row">
      <button type="button" class="primary" disabled={busy} onclick={() => save(pick)}>Save time zone</button>
      {#if device && device !== zs.zone}
        <button type="button" disabled={busy} onclick={() => save(device)}>Use this device's zone, {device}</button>
      {/if}
    </div>
  </div>
  {#if valid(pick)}<p class="muted small" aria-live="polite">It is {clockIn(pick)} in {pick}.</p>{/if}
  {#if problem}<p class="err" role="alert">{problem}</p>{/if}
  {#if notice}<p class="ok" role="status">{notice}</p>{/if}
</div>

<style>
  .zonesettings .fields { display: flex; flex-direction: column; gap: 0.5rem; align-items: stretch; }
  .zonesettings input { width: 100%; max-width: 32rem; box-sizing: border-box; }
  .zonesettings .row { display: flex; flex-wrap: wrap; gap: 0.5rem; }
  .zonesettings button { max-width: 100%; white-space: normal; }
</style>
