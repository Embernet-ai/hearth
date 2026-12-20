<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
  const palette = ['#60a5fa', '#34d399', '#c084fc', '#f472b6', '#22d3ee', '#fbbf24', '#fb923c', '#a3e635', '#f87171', '#2dd4bf', '#818cf8', '#e879f9'];
  const legend = $derived((dot?.Exec?.Legend ?? []) as any[]);
  const colorFor = (e: any) => {
    // The company view and one person's calendar give each person their own colour, the same one on every month.
    if (legend.length) {
      const i = legend.findIndex((o: any) => o.Name === e?.OwnerName);
      return palette[(i < 0 ? 0 : i) % palette.length];
    }
    if (!e?.Shared) return 'var(--accent)';
    const i = (dot?.Sharing?.Others ?? []).findIndex((o: any) => o.OwnerName === e.OwnerName);
    return palette[(i < 0 ? 0 : i) % palette.length];
  };
  const ownerColor = (i: number) => palette[i % palette.length];
  const withQ = $derived((dot?.Sharing?.With ?? []).map((w) => "&with=" + encodeURIComponent(w)).join("") + (dot?.Exec?.Q ?? ""));
  const view = $derived(dot?.Exec?.View ?? "");
  const person = $derived(dot?.Exec?.Person ?? "");
  const named = $derived(legend.length > 0 || view === "all");
  const heading = $derived(view === "exec" ? "Executive Calendar" : view === "all" ? "Everyone's calendar" : person ? ((dot?.Exec?.People ?? []).find((p: any) => p.ID === person)?.Name ?? "Employee") + "'s calendar" : "Calendar");
  const monthQ = $derived(F.dateonly(dot?.Month).slice(0, 7));
</script>

{#snippet content(dot: any)}
<section>
  <h1>{heading}</h1>
  {#if dot?.Exec?.On}
  <nav  class="row wrap tabs"  data-exec-tabs  aria-label="Which calendar">
    <a  class={"tab" + (!view && !person ? " on" : "")}  href={"/calendar?month=" + monthQ}>My calendar</a>
    {#if dot?.Exec?.SpaceID}<a  class={"tab" + (view === "exec" ? " on" : "")}  href={"/calendar?view=exec&month=" + monthQ}  data-tab-exec>Executive Calendar</a>{/if}
    <a  class={"tab" + (view === "all" ? " on" : "")}  href={"/calendar?view=all&month=" + monthQ}  data-tab-all>Everyone</a>
    <form  method="get"  action="/calendar"  class="row picker"  data-person-picker>
      <input  type="hidden"  name="month"  value={monthQ}>
      <select  name="person"  aria-label="An employee's calendar"  onchange={(e) => e.currentTarget.form.requestSubmit()}>
        <option  value="">An employee's calendar</option>
        {#each (dot?.Exec?.People ?? []) as p}<option  value={S(p?.ID)}  selected={person === p?.ID}>{p?.Name}</option>{/each}
      </select>
      <noscript><button  type="submit"  class="ghost small">Open</button></noscript>
    </form>
  </nav>
  {/if}
  {#if view === "exec"}
  <p  class="muted small">The Executive team's own calendar. Everyone on the Executive team reads it and adds to it, and nobody has to share it.</p>
  {:else if view === "all"}
  <p  class="muted small">Every employee's events in one place, each person in their own colour. Events they marked private show as busy.</p>
  {:else if person}
  <p  class="muted small">Events on this person's calendar. Events they marked private show as busy.</p>
  {:else}
  <p  class="muted small">
    Your own events, your department's, and the work assigned to you that falls
    due. Due dates are read from the tasks themselves rather than copied
    here, so they cannot drift apart from them.
  </p>
  {/if}
  {#if named && legend.length}
  <div  class="row wrap legend"  data-people-legend>
    {#each legend as o, i}<span  class="key"><i  style={"background:" + palette[i % palette.length]}></i>{o.Name}</span>{/each}
  </div>
  {/if}

  <div  class="row spread">
    <div  class="row">
      <a  class="chip"  href={("/calendar?month=" + S(dot?.PrevMonth) + withQ)}>Previous</a>
      <span  class="muted">{F.month(dot?.Month)}</span>
      <a  class="chip"  href={("/calendar?month=" + S(dot?.NextMonth) + withQ)}>Next</a>
    </div>
  </div>

  {#if dot?.Sharing && !view && !person}
  <form  method="get"  action="/calendar"  class="row wrap legend"  data-calendars  aria-label="Calendars shown">
    <span  class="key"><i  style="background:var(--accent)"></i>Mine</span>
    {#each F.rng(dot?.Sharing?.Others) as [ko, o]}
      {#if !F.t(o?.Implicit)}
      <label  class="key"><input  type="checkbox"  name="with"  value={S(o?.OwnerID)}  style={"accent-color:" + ownerColor(Number(ko))}  checked={(dot?.Sharing?.With ?? []).includes(o?.OwnerID)}  onchange={(e) => e.currentTarget.form.requestSubmit()}><i  style={"background:" + ownerColor(Number(ko))}></i>{o?.OwnerName}{#if F.t(o?.CanEdit)} <span  class="tag">can edit</span>{/if}</label>
      {/if}
    {/each}
    <noscript><button  type="submit"  class="ghost small">Show</button></noscript>
    <input  type="hidden"  name="month"  value={F.dateonly(dot?.Month).slice(0, 7)}>
  </form>
  <details  class="card sharing"  data-sharing>
    <summary>Sharing <span  class="muted small">{#if F.len(dot?.Sharing?.Mine) > 0}with {F.len(dot?.Sharing?.Mine)} {F.len(dot?.Sharing?.Mine) === 1 ? "person or team" : "people and teams"}{:else}only you{/if}</span></summary>
    <ul  data-my-shares  class="shares">
      {#each F.rng(dot?.Sharing?.Mine) as [km, m]}
      <li><span>{m?.GranteeName}{#if F.eq(m?.Kind, "team")} <span  class="tag">team</span>{/if} <span  class="muted small">{#if F.t(m?.CanEdit)}can add and remove events{:else}can see it{/if}</span></span>
        <form  method="post"  action={"/calendar/share/" + S(m?.ID) + "/remove"}><button  type="submit"  class="ghost small">Stop sharing</button></form></li>
      {:else}
      <li  class="muted">Your calendar is only yours.</li>
      {/each}
    </ul>
    <form  method="post"  action="/calendar/share"  class="row wrap"  data-share>
      <select  name="person"  aria-label="Colleague"><option  value="">A colleague</option>{#each F.rng(dot?.Sharing?.People) as [kp, p]}<option  value={S(p?.ID)}>{p?.Name}</option>{/each}</select>
      <select  name="team"  aria-label="Team"><option  value="">or a team</option>{#each F.rng(dot?.Sharing?.Teams) as [kt, t]}<option  value={S(t?.ID)}>{t?.Name}</option>{/each}</select>
      <select  name="edit"  aria-label="What they may do"><option  value="">See my events</option><option  value="1">See, add and remove events</option></select>
      <button  type="submit">Share</button>
    </form>
  </details>
  {/if}

  <table  class="list calendar">
    <thead>
      <tr>
        <th>Sun</th><th>Mon</th><th>Tue</th><th>Wed</th>
        <th>Thu</th><th>Fri</th><th>Sat</th>
      </tr>
    </thead>
    <tbody>
      {#each F.rng(dot?.Days) as [k1, d1]}
        <tr>
          {#each F.rng(d1) as [k2, d2]}
            <td  class={"calcell" + S((F.t(F.not(d2?.InMonth)) ? (" muted") : "")) + S((F.t(d2?.Today) ? (" on") : ""))}>
              <div  class="small">{F.day(d2?.Date)}</div>
              {#each F.rng(d2?.Entries) as [k3, d3]}
                {#if F.t(d3?.DocumentID)}
                  <a  class="tag"  href={("/documents/" + S(d3?.DocumentID))}>{d3?.Title}</a>
                {:else if F.t(d3?.Link)}
                  
                  <a  class="tag"  href={(S(d3?.Link))}  title="from Google">{d3?.Title}</a>
                {:else}
                  <button  type="button"  class={"evchip hc-ev" + (d3?.Masked ? " busy" : "")}  popovertarget={"ev-" + S(d3?.ID || k3)}  style={"--c:" + colorFor(d3)}  title={S(d3?.Title)}>{#if named && d3?.OwnerName}<b>{S(d3?.OwnerName).split(" ")[0]}</b> {/if}{d3?.Title}</button>
                  <div  popover="auto"  id={"ev-" + S(d3?.ID || k3)}  class="evpop"  style={"--c:" + colorFor(d3)}>
                    <h4>{d3?.Title}</h4>
                    <p  class="muted small">{F.date(d3?.StartsAt)}{#if !F.t(d3?.AllDay)}, {F.timeofday(d3?.StartsAt)} to {F.timeofday(d3?.EndsAt)}{/if}{#if F.t(d3?.OwnerName)}<br>{d3?.OwnerName}{/if}{#if F.t(d3?.Place)}<br>{d3?.Place}{/if}</p>
                    {#if F.t(d3?.Notes)}<p  class="small">{d3?.Notes}</p>{/if}
                    {#if F.t(d3?.Repeats)}<p  class="muted small"  data-repeats>{d3?.Repeats}{#if F.t(d3?.Changed)} &middot; this one was changed{/if}</p>{/if}
                    {#if F.t(d3?.ID) && S(d3?.Kind) === "event" && !S(d3?.Title).startsWith("Out: ") && !d3?.Masked}
                    <div  class="row">
                      {#if F.t(dot?.Meet?.On)}<form  method="post"  action="/meetings"  data-event-meeting={S(d3?.ID)}><input  type="hidden"  name="event"  value={S(d3?.ID)}><button  class="small"  title="Start or join the video meeting for this event">Join meeting</button></form>{/if}
                      {#if !F.t(d3?.Shared) || F.t(d3?.Editable)}
                        {#if F.t(d3?.SeriesID)}
                          <details  data-series-edit={S(d3?.ID)}>
                            <summary  class="ghost small">Change</summary>
                            <form  method="post"  action={"/calendar/" + S(d3?.ID) + "/edit"}  class="stack">
                              <input  name="title"  required value={S(d3?.Title)}  aria-label="Title">
                              <input  name="location"  value={S(d3?.Place)}  placeholder="Where"  aria-label="Where">
                              <input  name="starts"  type="datetime-local"  required value={F.dateonly(d3?.StartsAt) + "T" + F.timeofday(d3?.StartsAt)}  aria-label="From">
                              <input  name="ends"  type="datetime-local"  value={F.dateonly(d3?.EndsAt) + "T" + F.timeofday(d3?.EndsAt)}  aria-label="To">
                              <input  name="notes"  value={S(d3?.Notes)}  placeholder="Notes"  aria-label="Notes">
                              <fieldset  class="scope"><legend  class="muted small">Change</legend>
                                <label><input  type="radio"  name="scope"  value="this"  checked> This event</label>
                                <label><input  type="radio"  name="scope"  value="following"> This and following events</label>
                                <label><input  type="radio"  name="scope"  value="all"> All events</label>
                              </fieldset>
                              <button  class="small">Save</button>
                            </form>
                          </details>
                          <details  data-series-delete={S(d3?.ID)}>
                            <summary  class="ghost small">Delete</summary>
                            <form  method="post"  action={"/calendar/" + S(d3?.ID) + "/delete"}  class="stack"  data-event-delete={S(d3?.ID)}>
                              <fieldset  class="scope"><legend  class="muted small">Delete</legend>
                                <label><input  type="radio"  name="scope"  value="this"  checked> This event</label>
                                <label><input  type="radio"  name="scope"  value="following"> This and following events</label>
                                <label><input  type="radio"  name="scope"  value="all"> All events</label>
                              </fieldset>
                              <button  class="ghost small">Delete</button>
                            </form>
                          </details>
                        {:else}
                          <form  method="post"  action={"/calendar/" + S(d3?.ID) + "/delete"}  data-confirm="Delete this event?"  data-event-delete={S(d3?.ID)}><button  class="ghost small">Delete</button></form>
                        {/if}
                      {/if}
                    </div>
                    {/if}
                  </div>
                {/if}
              {/each}
            </td>
          {/each}
        </tr>
      {/each}
    </tbody>
  </table>

  <h3>Add an event</h3>
  <form  method="post"  action="/calendar"  class="stack card">
    <div  class="row">
      <input  name="title"  required placeholder="What it is"  aria-label="Title"  style="flex:1">
      <input  name="location"  placeholder="Where"  aria-label="Where"  style="width:12rem">
    </div>
    <div  class="row">
      <label  for="starts">From</label>
      <input  id="starts"  name="starts"  type="datetime-local"  required aria-label="From">
      <label  for="ends">To</label>
      <input  id="ends"  name="ends"  type="datetime-local"  aria-label="To">
      <label  for="all_day">All day</label>
      <input  id="all_day"  name="all_day"  type="checkbox"  value="1">
    </div>
    <p  class="muted small">
      For an all-day event, tick the box and give the dates only. A day is a
      date rather than a time, which is what keeps it on the right day for
      somebody reading it in another timezone.
    </p>
    <div  class="row wrap"  data-repeat>
      <label  for="repeat">Repeat</label>
      <select  id="repeat"  name="repeat"  aria-label="Repeat">
        <option  value="none">Does not repeat</option>
        <option  value="daily">Daily</option>
        <option  value="weekdays">Every weekday</option>
        <option  value="weekly">Weekly</option>
        <option  value="monthly">Monthly</option>
        <option  value="yearly">Yearly</option>
      </select>
      <label  for="interval">every</label>
      <input  id="interval"  name="interval"  type="number"  min="1"  max="999"  value="1"  style="width:4.5rem"  aria-label="Every how many">
      <span  class="muted small">(days, weeks, months or years)</span>
    </div>
    <div  class="row wrap">
      <span  class="muted small">Weekly on</span>
      {#each ["SU", "MO", "TU", "WE", "TH", "FR", "SA"] as dy}<label  class="key"><input  type="checkbox"  name="days"  value={dy}> {dy}</label>{/each}
      <select  name="month_mode"  aria-label="Monthly on">
        <option  value="day">Monthly on the same date</option>
        <option  value="weekday">Monthly on the same weekday</option>
      </select>
    </div>
    <div  class="row wrap">
      <label  for="end">Ends</label>
      <select  id="end"  name="end"  aria-label="Ends">
        <option  value="never">Never</option>
        <option  value="on">On a day</option>
        <option  value="after">After a number of times</option>
      </select>
      <input  name="until"  type="date"  aria-label="Last day">
      <input  name="count"  type="number"  min="1"  max="1000"  placeholder="Times"  style="width:6rem"  aria-label="How many times">
    </div>
    <div  class="row">
      <select  name="department"  aria-label="Whose">
        <option  value="">Mine</option>
        {#each F.rng(dot?.Departments) as [k4, d4]}<option  value={S(d4?.ID)}  selected={view === "exec" && S(d4?.ID) === dot?.Exec?.SpaceID}>{d4?.Name}</option>{/each}
      </select>
      {#if dot?.Exec?.PrivateOn}<label  class="key"  title="Only you and a super admin see what it is; everybody else who can look sees busy"><input  type="checkbox"  name="private"  value="1"> Private</label>{/if}
      {#each [1] as _}{#if (dot?.Sharing?.Others ?? []).some((o) => o?.CanEdit)}
      <select  name="calendar"  aria-label="On whose calendar"><option  value="">On my calendar</option>{#each F.rng(dot?.Sharing?.Others) as [kc, c]}{#if F.t(c?.CanEdit)}<option  value={S(c?.OwnerID)}>{c?.OwnerName}'s calendar</option>{/if}{/each}</select>
      {/if}{/each}
      <input  name="notes"  placeholder="Notes"  aria-label="Notes"  style="flex:1">
      <button  type="submit">Add</button>
    </div>
  </form>

  <h3>On your phone</h3>
  {#if F.t(dot?.FeedToken)}
    
    <p  class="err">
      This is the only time this address is shown. Copy it now. Subscribing to
      it in a calendar application gives that application read access to
      everything on this page, so treat it like a password.
    </p>
    <p><code>{dot?.BaseURL}/calendar/feed/{dot?.FeedToken}.ics</code></p>
  {/if}

  <p  class="muted small">
    A subscription is read only and covers only what you can already see. If an
    address is ever shared by accident, replace it: the previous one stops
    working immediately.
  </p>
  <form  method="post"  action="/calendar/feed"  class="row">
    {#if F.t(dot?.HasFeed)}
      <span  class="muted small">A feed has existed since {F.date(dot?.FeedMadeAt)}.</span>
      <button  type="submit"  name="action"  value="issue"  class="ghost small">Replace the address</button>
      <button  type="submit"  name="action"  value="revoke"  class="ghost small">Turn it off</button>
    {:else}
      <button  type="submit"  name="action"  value="issue">Create a subscribable address</button>
    {/if}
  </form>
  {#if F.t(dot?.DAV?.On)}
    <h3>Phone and desktop calendar apps</h3>
    {#if F.t(dot?.DAV?.New)}
      <p  class="err">
        This is the only time this app password is shown. Copy it now.
      </p>
      <p>User name <code>{dot?.DAV?.New?.Username}</code></p>
      <p>Password <code>{dot?.DAV?.New?.Secret}</code></p>
    {/if}
    <p  class="muted small">
      Calendar address <code>{dot?.DAV?.CalURL}</code><br>
      Contacts address <code>{dot?.DAV?.CardURL}</code><br>
      Add either as a CalDAV or CardDAV account on your phone or computer, with an app password below. The app reads and changes
      your calendar and the contacts you can see, and nothing more. Make one for each device so you can end one on its own.
    </p>
    {#if F.t(dot?.DAV?.Passwords)}
      <ul  class="files">
        {#each F.rng(dot?.DAV?.Passwords) as [kd, p]}
          <li  class="row spread">
            <span>{p?.Label} <span  class="muted small">{p?.Username}{#if F.t(p?.LastUsed)} &middot; last used {F.date(p?.LastUsed)}{/if}</span></span>
            <form  method="post"  action={"/calendar/dav/" + S(p?.ID) + "/remove"}  class="inline">
              <button  type="submit"  class="ghost small"  title="Remove">&times;</button>
            </form>
          </li>
        {/each}
      </ul>
    {/if}
    <form  method="post"  action="/calendar/dav"  class="row">
      <input  name="label"  placeholder="Which device, such as My phone"  aria-label="Device name"  style="flex:1">
      <button  type="submit">Make an app password</button>
    </form>
  {/if}
</section>
{/snippet}
{@render content(dot)}

<style>
  .legend { gap: 0.9rem; margin: 0.5rem 0 0.75rem; align-items: center; }
  .key { display: inline-flex; align-items: center; gap: 0.35rem; font-size: 0.85rem; }
  .key i { width: 0.7rem; height: 0.7rem; border-radius: 3px; display: inline-block; }
  .sharing { margin-bottom: 1rem; padding: 0.6rem 0.9rem; }
  .sharing summary { cursor: pointer; font-weight: 600; }
  .sharing .shares { list-style: none; padding: 0; margin: 0.75rem 0; display: grid; gap: 0.4rem; }
  .sharing .shares li { display: flex; justify-content: space-between; align-items: center; gap: 0.5rem; }
  :global(table.calendar td.calcell) { vertical-align: top; padding: 0.55rem 0.5rem; min-height: 6.5rem; height: 6.5rem; }
  :global(table.calendar td.calcell .small) { margin-bottom: 0.3rem; }
  /* hc-ev keeps the global tonal button style off the chip, which would wipe its colour */
  .evchip.hc-ev { display: block; width: 100%; text-align: left; margin: 0 0 0.25rem; padding: 0.12rem 0.45rem; font-size: 0.78rem; font-weight: 500; line-height: 1.3; color: var(--fg); background: color-mix(in srgb, var(--c) 20%, transparent); border: 0; border-left: 3px solid var(--c); border-radius: 4px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; cursor: pointer; }
  .evchip.hc-ev b { font-weight: 700; }
  .evchip.hc-ev.busy { color: var(--muted, var(--fg)); background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--c) 18%, transparent) 0 6px, transparent 6px 12px); font-style: italic; }
  .tabs { gap: 0.4rem; margin: 0.25rem 0 0.75rem; align-items: center; }
  .tab { padding: 0.3rem 0.85rem; border-radius: 999px; border: 1px solid var(--line-strong); color: var(--fg); text-decoration: none; font-size: 0.9rem; }
  .tab.on { background: var(--accent); border-color: var(--accent); color: var(--accent-fg, #fff); font-weight: 600; }
  .picker { margin-left: auto; }
  .evchip.hc-ev:hover { background: color-mix(in srgb, var(--c) 32%, transparent); }
  .evpop { margin: auto; min-width: min(20rem, 90vw); padding: 0.9rem 1.1rem; background: var(--panel); color: var(--fg); border: 1px solid var(--line-strong); border-top: 3px solid var(--c); border-radius: 10px; }
  .evpop h4 { margin: 0 0 0.3rem; }
  .evpop .row { gap: 0.5rem; margin-top: 0.6rem; }
</style>
