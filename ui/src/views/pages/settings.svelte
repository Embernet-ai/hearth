<script lang="ts" module>
  // A tab opened from the keyboard draws the page again, so the tab that was focused is named here and focused once the page is back.
  let refocus = '';
</script>

<script lang="ts">
  // @ts-nocheck
  import { onMount } from 'svelte';
  import { F, S, A } from '../../lib/gofuncs';
  import ZoneSettings from '../../components/ZoneSettings.svelte';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);

  // Settings is one page with a row of tabs, a section to a tab. Each tab is a real link to /settings?tab=<id>, so it opens in
  // a new tab, reads in the address bar, and Back goes to the tab before. The router is only loaded in the browser: it reads the
  // address at once, and a page drawn on the server (or read without scripts) shows the first tab.
  let router: any = $state(null);
  onMount(() => {
    import('../../lib/router.svelte').then((m) => { router = m.router; });
    if (refocus) { document.getElementById(refocus)?.focus(); refocus = ''; }
  });

  const personalOn = true;
  const adminOn = $derived(F.t(F.or(dot?.IsAdmin, F.m(dot?.Can, "Has", "people"), F.m(dot?.Can, "Has", "agents"), F.m(dot?.Can, "Has", "audit"), F.m(dot?.Can, "Has", "finance"))));
  const personalTabs = $derived([
    { id: 'account', label: 'Account', on: true },
    { id: 'connections', label: 'Connections', on: F.t(dot?.ConnectorsOn) },
    { id: 'notifications', label: 'Notifications', on: true },
    { id: 'timezone', label: 'Time zone', on: true },
    { id: 'outbox', label: 'Outbox', on: true },
    { id: 'phone', label: 'Phone app', on: true },
    { id: 'blocklist', label: 'Block list', on: true },
    { id: 'booking', label: 'Booking and devices', on: true },
    { id: 'worktools', label: 'Work tools', on: true },
    { id: 'archive', label: 'Archive', on: true },
    { id: 'ai', label: 'Connect your AI', on: true },
    { id: 'tutorial', label: 'Tutorial', on: true },
  ].filter((t) => t.on));
  const adminTabs = $derived([
    { id: 'people', label: 'People', on: F.t(F.or(dot?.IsAdmin, F.m(dot?.Can, "Has", "people"))) },
    { id: 'automation', label: 'Automation', on: F.t(F.or(dot?.IsAdmin, F.m(dot?.Can, "Has", "agents"))) },
    { id: 'oversight', label: 'Oversight', on: F.t(F.or(dot?.IsAdmin, F.m(dot?.Can, "Has", "audit"))) },
    { id: 'compliance', label: 'Compliance and usage', on: F.t(dot?.IsAdmin) },
    { id: 'billing', label: 'Billing', on: F.t(F.or(dot?.IsAdmin, F.m(dot?.Can, "Has", "finance"))) },
  ].filter((t) => t.on));
  const ids = $derived([...personalTabs, ...(adminOn ? adminTabs : [])].map((t) => t.id));
  const search = $derived(router ? new URL(router.current, 'http://hearth.invalid').search : typeof location === 'undefined' ? '' : location.search);
  const want = $derived(new URLSearchParams(search).get('tab') ?? '');
  const active = $derived(ids.includes(want) ? want : ids[0]);

  let bar: HTMLElement | undefined = $state();
  $effect(() => {
    active;
    bar?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]')?.scrollIntoView?.({ inline: 'nearest', block: 'nearest' });
  });
  // Arrow keys move along the tabs and open the one they land on; Home and End go to the ends.
  function keys(e: KeyboardEvent) {
    const all = [...(bar?.querySelectorAll<HTMLElement>('[role="tab"]') ?? [])];
    const at = all.indexOf(document.activeElement as HTMLElement);
    if (at < 0) return;
    const to = e.key === 'ArrowRight' || e.key === 'ArrowDown' ? (at + 1) % all.length : e.key === 'ArrowLeft' || e.key === 'ArrowUp' ? (at - 1 + all.length) % all.length : e.key === 'Home' ? 0 : e.key === 'End' ? all.length - 1 : -1;
    if (to < 0) return;
    e.preventDefault();
    refocus = all[to].id;
    setTimeout(() => { refocus = ''; }, 3000);
    all[to].focus();
    all[to].click();
  }
</script>

{#snippet content(dot: any)}
<section  class="settingspage">
  <h1>Settings</h1>

  <nav  class="settingstabs"  aria-label="Settings sections"  bind:this={bar}  onkeydown={keys}>
    <div  class="settinggroup personal">
      <h2>Personal</h2>
      <div  class="settablist"  role="tablist"  aria-label="Personal">
        {#each personalTabs as t (t.id)}
            <a  class="settab"  role="tab"  id={'settabl-' + t.id}  href={'/settings?tab=' + t.id}  aria-controls={'settab-' + t.id}  aria-selected={active === t.id}  tabindex={active === t.id ? 0 : -1}>{t.label}</a>
        {/each}
      </div>
    </div>
    {#if adminOn}
      <div  class="settinggroup admin">
        <h2>Administration</h2>
        <div  class="settablist"  role="tablist"  aria-label="Administration">
          {#each adminTabs as t (t.id)}
            <a  class="settab"  role="tab"  id={'settabl-' + t.id}  href={'/settings?tab=' + t.id}  aria-controls={'settab-' + t.id}  aria-selected={active === t.id}  tabindex={active === t.id ? 0 : -1}>{t.label}</a>
        {/each}
        </div>
      </div>
    {/if}
  </nav>
  {#if adminOn}<p  class="muted small settingsnote"  hidden={!adminTabs.some((t) => t.id === active)}>Each group only shows for an account that holds its grant.</p>{/if}

  <div  class="settingspanels">
      <div  class="settingspanel card"  role="tabpanel"  id="settab-account"  aria-labelledby="settabl-account"  hidden={active !== 'account'}>
        <h3>Account</h3>
        <a  class="settinglink"  href={("/account")}><span  class="sl-title">Password and sign-in</span><span  class="sl-note">Your password and your picture.</span></a>
        <a  class="settinglink"  href={("/departments/request")}><span  class="sl-title">My departments</span><span  class="sl-note">Which departments you belong in. They decide who approves your hours.</span></a>
      </div>
      {#if F.t(dot?.ConnectorsOn)}
      <div  class="settingspanel card"  role="tabpanel"  id="settab-connections"  aria-labelledby="settabl-connections"  hidden={active !== 'connections'}>
        <h3>Connections</h3>
        <a  class="settinglink"  href={("/settings/connectors")}><span  class="sl-title">Microsoft 365 and Google Workspace</span><span  class="sl-note">Connect your own account for calendar, contacts, mail and files.</span></a>
        <a  class="settinglink"  href={("/mailbox")}><span  class="sl-title">Mailbox</span><span  class="sl-note">Read, send, reply, forward and file your Microsoft 365 or Google mail.</span></a>
        <a  class="settinglink"  href={("/cloud")}><span  class="sl-title">Cloud files</span><span  class="sl-note">Open, upload, edit, move and delete files in OneDrive, SharePoint and Drive.</span></a>
      </div>
      {/if}
      <div  class="settingspanel card"  role="tabpanel"  id="settab-notifications"  aria-labelledby="settabl-notifications"  hidden={active !== 'notifications'}>
        <h3>Notifications</h3>
        <a  class="settinglink"  href={("/inbox#notifications")}><span  class="sl-title">Email, digest and quiet hours</span><span  class="sl-note">How often email reaches you, and when it stays quiet.</span></a>
      </div>
      <div  class="settingspanel card"  role="tabpanel"  id="settab-timezone"  aria-labelledby="settabl-timezone"  hidden={active !== 'timezone'}>
        <h3>Time zone</h3>
        <ZoneSettings {pg} />
        <a  class="settinglink"  href={("/inbox#notifications")}><span  class="sl-title">Email, digest and quiet hours</span><span  class="sl-note">Quiet hours and the daily digest follow this zone.</span></a>
      </div>
      <div  class="settingspanel card"  role="tabpanel"  id="settab-outbox"  aria-labelledby="settabl-outbox"  hidden={active !== 'outbox'}>
        <h3>Outbox</h3>
        <a  class="settinglink"  href={("/outbox")}><span  class="sl-title">Not sent yet, and waiting on you</span><span  class="sl-note">What you did away from a signal, and anything that needs you to decide. It works with no connection.</span></a>
      </div>
      <div  class="settingspanel card"  role="tabpanel"  id="settab-phone"  aria-labelledby="settabl-phone"  hidden={active !== 'phone'}>
        <h3>Phone app</h3>
        <a  class="settinglink"  href={("/connect")}><span  class="sl-title">Hearth server address</span><span  class="sl-note">Point the phone app at your own Hearth server. The address is checked, then you sign in there.</span></a>
      </div>
      <div  class="settingspanel card"  role="tabpanel"  id="settab-blocklist"  aria-labelledby="settabl-blocklist"  hidden={active !== 'blocklist'}>
        <h3>Block list</h3>
        <a  class="settinglink"  href={("/settings/blocklist")}><span  class="sl-title">People and companies nobody contacts</span><span  class="sl-note">Every email, campaign and send in Hearth refuses them. An admin adds and removes.</span></a>
      </div>
      <div  class="settingspanel card"  role="tabpanel"  id="settab-booking"  aria-labelledby="settabl-booking"  hidden={active !== 'booking'}>
        <h3>Booking and devices</h3>
        <a  class="settinglink"  href={("/settings/booking")}><span  class="sl-title">Booking pages</span><span  class="sl-note">A public link where anybody picks a time with you, no account needed.</span></a>
        <a  class="settinglink"  href={("/settings/devices")}><span  class="sl-title">Devices</span><span  class="sl-note">The browsers and phones signed in as you. Sign out any you do not use.</span></a>
      </div>
      <div  class="settingspanel card"  role="tabpanel"  id="settab-worktools"  aria-labelledby="settabl-worktools"  hidden={active !== 'worktools'}>
        <h3>Work tools</h3>
        <a  class="settinglink"  href={("/tags")}><span  class="sl-title">Tags</span><span  class="sl-note">The labels items carry.</span></a>
        <a  class="settinglink"  href={("/github")}><span  class="sl-title">GitHub</span><span  class="sl-note">Repositories and pull requests linked to work.</span></a>
        <a  class="settinglink"  href={("/import")}><span  class="sl-title">Import from ClickUp</span><span  class="sl-note">Bring ClickUp tasks in as tasks or work orders.</span></a>
        {#if F.t(dot?.CanManageSpaces)}<a  class="settinglink"  href={("/admin/departments")}><span  class="sl-title">Departments</span><span  class="sl-note">Make, rename, move and archive departments and their folders, and say who belongs to each.</span></a>{/if}
      </div>
      <div  class="settingspanel card"  role="tabpanel"  id="settab-archive"  aria-labelledby="settabl-archive"  hidden={active !== 'archive'}>
        <h3>Archive</h3>
        <a  class="settinglink"  href={("/archive")}><span  class="sl-title">Archived work and records</span><span  class="sl-note">Everything removed is kept. See who removed it and when, and restore it.</span></a>
      </div>
      <div  class="settingspanel card"  role="tabpanel"  id="settab-ai"  aria-labelledby="settabl-ai"  hidden={active !== 'ai'}>
        <h3>Connect your AI</h3>
        <a  class="settinglink"  href={("/settings/ai")}><span  class="sl-title">Hearth's Assistant, Claude, ChatGPT and Grok</span><span  class="sl-note">The address and sign-in to add Hearth to your assistant, and the prompt that files your daily report for you.</span></a>
        {#if F.t(dot?.IsAdmin)}<a  class="settinglink"  href={("/settings/ai#admin")}><span  class="sl-title">Assistants people bring (admin)</span><span  class="sl-note">Allow or turn off bring-your-own assistants, see which are connected and when they were last used, and revoke one.</span></a>{/if}
      </div>
      <div  class="settingspanel card"  role="tabpanel"  id="settab-tutorial"  aria-labelledby="settabl-tutorial"  hidden={active !== 'tutorial'}>
        <h3>Tutorial</h3>
        <a  class="settinglink"  href={("/settings/tutorial")}><span  class="sl-title">Learn Hearth in your own practice company</span><span  class="sl-note">Practice with nothing real at stake.</span></a>
      </div>
      {#if F.t(F.or(dot?.IsAdmin, F.m(dot?.Can, "Has", "people")))}
      <div  class="settingspanel card"  role="tabpanel"  id="settab-people"  aria-labelledby="settabl-people"  hidden={active !== 'people'}>
        <h3>People</h3>
        <a  class="settinglink"  href={("/people")}><span  class="sl-title">People</span><span  class="sl-note">Everyone with an account, and what each can reach.</span></a>
          <a  class="settinglink"  href={("/teams")}><span  class="sl-title">Teams</span><span  class="sl-note">Groups you can share work with as one.</span></a>
      </div>
      {/if}
      {#if F.t(F.or(dot?.IsAdmin, F.m(dot?.Can, "Has", "agents")))}
      <div  class="settingspanel card"  role="tabpanel"  id="settab-automation"  aria-labelledby="settabl-automation"  hidden={active !== 'automation'}>
        <h3>Automation</h3>
        <a  class="settinglink"  href={("/rules")}><span  class="sl-title">Rules</span><span  class="sl-note">When this happens, do that.</span></a>
          <a  class="settinglink"  href={("/agents")}><span  class="sl-title">Agents</span><span  class="sl-note">Accounts for automation, with only the grants they were given.</span></a>
          <a  class="settinglink"  href={("/settings/mail")}><span  class="sl-title">Email</span><span  class="sl-note">How notifications leave Hearth by email.</span></a>
          <a  class="settinglink"  href={("/integrations")}><span  class="sl-title">API</span><span  class="sl-note">Tokens that let other systems act as a person.</span></a>
          <a  class="settinglink"  href={("/settings/connectors")}><span  class="sl-title">Connectors</span><span  class="sl-note">Microsoft 365 and Google Workspace: which are on, and who is connected.</span></a>
      </div>
      {/if}
      {#if F.t(F.or(dot?.IsAdmin, F.m(dot?.Can, "Has", "audit")))}
      <div  class="settingspanel card"  role="tabpanel"  id="settab-oversight"  aria-labelledby="settabl-oversight"  hidden={active !== 'oversight'}>
        <h3>Oversight</h3>
        <a  class="settinglink"  href={("/audit")}><span  class="sl-title">Audit</span><span  class="sl-note">Permission changes, deletions and exports, with who did them.</span></a>
          <a  class="settinglink"  href={("/ops/jobs")}><span  class="sl-title">Ops</span><span  class="sl-note">Background work, and where it stands.</span></a>
      </div>
      {/if}
      {#if F.t(dot?.IsAdmin)}
      <div  class="settingspanel card"  role="tabpanel"  id="settab-compliance"  aria-labelledby="settabl-compliance"  hidden={active !== 'compliance'}>
        <h3>Compliance and usage</h3>
        <a  class="settinglink"  href={("/settings/mailserver")}><span  class="sl-title">Mail server</span><span  class="sl-note">Where the company mail lives, so each person can read and send from Hearth.</span></a>
          <a  class="settinglink"  href={("/settings/assistant")}><span  class="sl-title">Assistant model</span><span  class="sl-note">Where the assistant gets its answers, and a button to test it.</span></a>
          <a  class="settinglink"  href={("/settings/retention")}><span  class="sl-title">Retention and legal hold</span><span  class="sl-note">How long messages, files and documents are kept, and holds that stop archiving.</span></a>
          <a  class="settinglink"  href={("/settings/ediscovery")}><span  class="sl-title">eDiscovery</span><span  class="sl-note">Search everything, archived included, and download the result.</span></a>
          <a  class="settinglink"  href={("/settings/matters")}><span  class="sl-title">Matters</span><span  class="sl-note">One search and one retention period for a whole client matter: folders, people, words and dates.</span></a>
          <a  class="settinglink"  href={("/settings/usage")}><span  class="sl-title">Usage report</span><span  class="sl-note">How each person uses the workspace, and what it stores.</span></a>
          <a  class="settinglink"  href={("/rooms")}><span  class="sl-title">Rooms</span><span  class="sl-note">Add the rooms and equipment people can book.</span></a>
      </div>
      {/if}
      {#if F.t(F.or(dot?.IsAdmin, F.m(dot?.Can, "Has", "finance")))}
      <div  class="settingspanel card"  role="tabpanel"  id="settab-billing"  aria-labelledby="settabl-billing"  hidden={active !== 'billing'}>
        <h3>Billing</h3>
        <a  class="settinglink"  href={("/reports/time")}><span  class="sl-title">Time report</span><span  class="sl-note">Hours by person for a period.</span></a>
          <a  class="settinglink"  href={("/time/imported")}><span  class="sl-title">Imported hours</span><span  class="sl-note">Hours from the ClickUp import, waiting to move to the right person.</span></a>
      </div>
      {/if}
  </div>
</section>
{/snippet}
{@render content(dot)}
