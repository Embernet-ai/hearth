<script lang="ts">
  // @ts-nocheck
  let { pg }: { pg: any; onEnv?: any } = $props();
  const s: any = $derived(pg?.Schedule);
  const manage = $derived(!!s?.Caps?.Manage);
  const admin = $derived(!!s?.Caps?.Admin);
  const k = $derived(s?.KPI);
  // Where a link or a form lands again: the same view of the same location.
  const keep = $derived({ site: s?.SiteID ?? '', view: s?.View ?? 'week', group: s?.Group ?? 'employee', d: s?.Anchor ?? '', filter: s?.Filter ?? '' });
  const href = (over: Record<string, string>) => {
    const q = new URLSearchParams();
    const m: Record<string, string> = { ...keep, ...over };
    for (const key of Object.keys(m)) if (m[key]) q.set(key, m[key]);
    return '/schedule?' + q.toString();
  };
  const weekdays = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];
  let tab = $state('approve');
</script>

<section class="card schedule" data-view={s?.View}>
  <h1>Schedule &amp; Time</h1>
  {#if pg?.Message}<p class="ok">{pg.Message}</p>{/if}
  {#if s?.Message}<p class="ok">{s.Message}</p>{/if}

  <!-- The toolbar: location, week navigation, view, grouping, and the schedule's actions. -->
  <div class="sched-toolbar">
    <form method="get" action="/schedule" class="row" aria-label="Location and view">
      <label>Location
        <select name="site">
          <option value="">All locations</option>
          {#each s?.Sites ?? [] as x}
            <option value={x.ID} selected={x.ID === s?.SiteID}>{x.Name}</option>
          {/each}
        </select>
      </label>
      <label>Group by
        <select name="group">
          <option value="employee" selected={s?.Group === 'employee'}>Employee</option>
          <option value="position" selected={s?.Group === 'position'}>Position</option>
          <option value="location" selected={s?.Group === 'location'}>Location</option>
        </select>
      </label>
      <input type="hidden" name="view" value={s?.View} />
      <input type="hidden" name="d" value={s?.Anchor} />
      <button type="submit" class="ghost small">Show</button>
    </form>
    <div class="row sched-nav">
      <a class="ghost small" href={href({ d: s?.Prev })} aria-label="Previous">&lsaquo; Previous</a>
      <strong class="sched-range">{s?.RangeLabel}</strong>
      <a class="ghost small" href={href({ d: s?.Next })} aria-label="Next">Next &rsaquo;</a>
      <a class="ghost small" href={href({ d: pg?.Today })}>Today</a>
    </div>
    <div class="row sched-views" role="group" aria-label="View">
      <a class={'ghost small' + (s?.View === 'day' ? ' on' : '')} href={href({ view: 'day' })}>Day</a>
      <a class={'ghost small' + (s?.View === 'week' ? ' on' : '')} href={href({ view: 'week' })}>Week</a>
      <a class={'ghost small' + (s?.View === 'month' ? ' on' : '')} href={href({ view: 'month' })}>Month</a>
    </div>
    {#if manage}
      <div class="row sched-actions">
        <details class="sched-pop">
          <summary class="ghost small">Templates</summary>
          <form method="post" action="/schedule/templates" class="stack">
            <input type="hidden" name="week" value={s?.WeekISO} />
            <input type="hidden" name="site" value={s?.SiteID} />
            <input type="hidden" name="keep_site" value={s?.SiteID} />
            <input type="hidden" name="keep_view" value={s?.View} />
            <input type="hidden" name="keep_d" value={s?.Anchor} />
            <label>Lay a template on this week
              <select name="apply">
                <option value="">Choose a template</option>
                {#each s?.Templates ?? [] as t}<option value={t}>{t}</option>{/each}
              </select>
            </label>
            <label>Or save this week as a template <input name="save_as" placeholder="Name" /></label>
            <button type="submit" class="primary small">Go</button>
          </form>
        </details>
        <details class="sched-pop">
          <summary class="ghost small">Copy week</summary>
          <form method="post" action="/schedule/copy-week" class="stack">
            <input type="hidden" name="site" value={s?.SiteID} />
            <input type="hidden" name="to" value={s?.WeekISO} />
            <input type="hidden" name="keep_site" value={s?.SiteID} />
            <input type="hidden" name="keep_view" value={s?.View} />
            <input type="hidden" name="keep_d" value={s?.Anchor} />
            <label>Copy the week starting <input type="date" name="from" required /></label>
            <p class="muted small">onto the week starting {s?.WeekISO}. The copies stay unpublished.</p>
            <button type="submit" class="primary small">Copy</button>
          </form>
        </details>
        <form method="post" action="/schedule/publish" class="inline">
          <input type="hidden" name="from" value={s?.RangeFrom} />
          <input type="hidden" name="to" value={s?.RangeTo} />
          <input type="hidden" name="site" value={s?.SiteID} />
          <input type="hidden" name="keep_site" value={s?.SiteID} />
          <input type="hidden" name="keep_view" value={s?.View} />
          <input type="hidden" name="keep_d" value={s?.Anchor} />
          <button type="submit" class="primary small" disabled={!s?.Unpublished}>Publish {s?.Unpublished} change{s?.Unpublished === 1 ? '' : 's'}</button>
        </form>
      </div>
    {/if}
  </div>

  <!-- The KPI strip: each tile goes to the list behind its number. -->
  {#if manage && k}
    <ul class="plain sched-kpis" aria-label="This view in numbers">
      <li><a href={href({ filter: '' })}><span>Scheduled hours</span><strong>{s.KPIHours}</strong></a></li>
      <li><a href={href({ filter: '' })}><span>Shifts</span><strong>{k.Shifts}</strong></a></li>
      {#if admin}<li><span>Est. labor</span><strong>${s.KPILabor}{k.LaborUnknown ? '+' : ''}</strong></li>{/if}
      <li><a href={href({ filter: 'overtime' })}><span>Overtime hours</span><strong>{s.KPIOvertime}</strong></a></li>
      <li><a href={href({ filter: 'open' })}><span>Open shifts</span><strong>{k.OpenShifts}</strong></a></li>
      <li><a href="#sched-rail"><span>Pending requests</span><strong>{k.PendingReqs + (s?.TimeOffToDecide?.length ?? 0)}</strong></a></li>
      <li><a href="#sched-rail"><span>Clocked in now</span><strong>{k.ClockedIn}</strong></a></li>
      <li><a href={href({ filter: 'unpublished' })}><span>Unpublished</span><strong>{k.Unpublished}</strong></a></li>
    </ul>
    {#if s?.Filter}<p class="muted small">Showing {s.Filter} only. <a href={href({ filter: '' })}>Show everything</a></p>{/if}
  {/if}

  <div class="sched-layout">
    <div class="sched-main">
      <!-- One day at a time on a phone: the day picker. -->
      <nav class="sched-daytabs" aria-label="Days">
        {#each s?.Days ?? [] as d}
          <a href={href({ d: d.Date, view: s?.View === 'month' ? 'week' : s?.View })} class={d.Selected ? 'on' : ''}>{d.Short}</a>
        {/each}
      </nav>

      {#if (s?.Rows ?? []).length === 0}
        <p class="muted">Nothing is scheduled in this view yet.</p>
      {/if}
      <div class={'sched-grid sched-' + s?.View} style={'--cols:' + (s?.Days?.length ?? 7)}>
        {#if s?.View !== 'month'}
          <div class="sched-head">
            <div class="sched-who"></div>
            {#each s?.Days ?? [] as d}
              <div class={'sched-day' + (d.Today ? ' today' : '') + (d.Selected ? ' sel' : '')}>{d.Label}</div>
            {/each}
          </div>
        {/if}
        {#each s?.Rows ?? [] as row}
          <div class={'sched-row' + (row.Open ? ' sched-open' : '')}>
            {#if s?.View !== 'month'}
              <div class="sched-who"><strong>{row.Name}</strong><span class="muted small">{row.Hours} h</span></div>
            {/if}
            {#each row.Cells ?? [] as cell}
              <div class={'sched-cell' + (cell.Date === s?.SelectedDay ? ' sel' : '')} data-date={cell.Date} data-row={row.Key}>
                {#if s?.View === 'month'}<span class="sched-dnum">{cell.Date.slice(8)}</span>{/if}
                {#each cell.Shifts ?? [] as sh}
                  <details class={'sched-chip' + (sh.Draft ? ' draft' : '') + (sh.Mine ? ' mine' : '')} id={'s-' + sh.ID} data-shift={sh.ID} draggable={manage ? 'true' : 'false'}
                    style={'--chip:' + sh.PositionColor}>
                    <summary>
                      <span class="sched-time">{sh.Label}</span>
                      <span class="sched-meta">{sh.Open ? 'Open' : sh.PersonName}{sh.PositionName ? ' · ' + sh.PositionName : ''}</span>
                    </summary>
                    <div class="sched-pop sched-detail">
                      <p class="small">{sh.DayLabel} at {sh.SiteName} · {sh.HoursText}{sh.BreakMinutes ? ' with a ' + sh.BreakMinutes + ' min break' : ''}{sh.Draft ? ' · not published' : ''}</p>
                      {#if sh.Notes}<p class="muted small">{sh.Notes}</p>{/if}
                      {#if manage}
                        <form method="post" action={'/schedule/shifts/' + sh.ID + '/change'} class="stack">
                          <input type="hidden" name="site_id" value={sh.SiteID} />
                          <input type="hidden" name="keep_site" value={s?.SiteID} />
                          <input type="hidden" name="keep_view" value={s?.View} />
                          <input type="hidden" name="keep_d" value={s?.Anchor} />
                          <div class="row">
                            <label>Date <input type="date" name="date" value={sh.Date} required /></label>
                            <label>Start <input type="time" name="start" value={sh.Start} required /></label>
                            <label>End <input type="time" name="end" value={sh.End} required /></label>
                          </div>
                          <div class="row">
                            <label>Position
                              <select name="position_id">
                                <option value="">None</option>
                                {#each s?.Positions ?? [] as p}<option value={p.ID} selected={p.ID === sh.PositionID}>{p.Name}</option>{/each}
                              </select>
                            </label>
                            <label>Who
                              <select name="person_id">
                                <option value="" selected={!sh.PersonID}>Open shift</option>
                                {#each s?.People ?? [] as p}<option value={p.ID} selected={p.ID === sh.PersonID}>{p.Name}</option>{/each}
                              </select>
                            </label>
                            <label>Break
                              <select name="break_minutes">
                                {#each [0, 15, 30, 45, 60] as b}<option value={b} selected={b === sh.BreakMinutes}>{b === 0 ? 'None' : b + ' min'}</option>{/each}
                              </select>
                            </label>
                          </div>
                          <label>Notes <textarea name="notes" rows="2">{sh.Notes}</textarea></label>
                          <label class="row"><input type="checkbox" name="override" value="1" /> Schedule anyway if a certification has expired (logged)</label>
                          <div class="row"><button type="submit" class="primary small">Save</button></div>
                        </form>
                        <form method="post" action={'/schedule/shifts/' + sh.ID + '/archive'} class="inline" data-confirm="Take this shift off the schedule? It can be restored from the archive.">
                          <input type="hidden" name="keep_site" value={s?.SiteID} />
                          <input type="hidden" name="keep_view" value={s?.View} />
                          <input type="hidden" name="keep_d" value={s?.Anchor} />
                          <button type="submit" class="ghost small">Remove</button>
                        </form>
                      {/if}
                      {#if sh.Mine && s?.Settings?.ShiftAcceptance}
                        <form method="post" action={'/schedule/shifts/' + sh.ID + '/respond'} class="row">
                          <button type="submit" name="confirm" value="1" class="primary small">Confirm</button>
                          <button type="submit" name="confirm" value="0" class="ghost small">Decline</button>
                        </form>
                      {/if}
                      {#if sh.Mine && !sh.Draft && s?.Settings?.AllowDrops}
                        <form method="post" action="/schedule/requests" class="row">
                          <input type="hidden" name="kind" value="drop" />
                          <input type="hidden" name="shift_id" value={sh.ID} />
                          <input name="comment" placeholder="Why (optional)" />
                          <button type="submit" class="ghost small">Give away</button>
                        </form>
                      {/if}
                      {#if sh.Open && !sh.Draft && !manage}
                        <form method="post" action="/schedule/requests" class="row">
                          <input type="hidden" name="kind" value="claim" />
                          <input type="hidden" name="shift_id" value={sh.ID} />
                          <button type="submit" class="primary small">Ask to take this shift</button>
                        </form>
                      {/if}
                    </div>
                  </details>
                {/each}
                {#if manage && s?.View !== 'month'}
                  <details class="sched-add">
                    <summary aria-label={'Add a shift on ' + cell.Date}>+</summary>
                    <div class="sched-pop sched-detail">
                      <form method="post" action="/schedule/shifts" class="stack">
                        <input type="hidden" name="date" value={cell.Date} />
                        <input type="hidden" name="keep_site" value={s?.SiteID} />
                        <input type="hidden" name="keep_view" value={s?.View} />
                        <input type="hidden" name="keep_d" value={s?.Anchor} />
                        <div class="row">
                          <label>Start <input type="time" name="start" value="08:00" required /></label>
                          <label>End <input type="time" name="end" value="16:00" required /></label>
                          <label>Break
                            <select name="break_minutes">
                              {#each [0, 15, 30, 45, 60] as b}<option value={b}>{b === 0 ? 'None' : b + ' min'}</option>{/each}
                            </select>
                          </label>
                        </div>
                        <label>Location
                          <select name="site_id" required>
                            {#each (s?.Sites ?? []).filter((x) => x.Schedulable) as x}<option value={x.ID} selected={x.ID === s?.SiteID}>{x.Name}</option>{/each}
                          </select>
                        </label>
                        <label>Position
                          <select name="position_id">
                            <option value="">None</option>
                            {#each s?.Positions ?? [] as p}<option value={p.ID}>{p.Name}</option>{/each}
                          </select>
                        </label>
                        <label>Employees (leave empty for an open shift)
                          <select name="person_id" multiple size="4">
                            {#each s?.People ?? [] as p}<option value={p.ID} selected={row.Key === 'e:' + p.ID}>{p.Name}</option>{/each}
                          </select>
                        </label>
                        <div class="row">
                          <label>Repeat
                            <select name="repeat">
                              <option value="">This day only</option>
                              <option value="weeks">Every N weeks</option>
                              <option value="weekdays">Weekdays</option>
                            </select>
                          </label>
                          <label>Every <input type="number" name="every_weeks" min="1" max="8" value="1" /> weeks</label>
                          <label>Until <input type="date" name="repeat_until" /></label>
                        </div>
                        <label>Notes <textarea name="notes" rows="2"></textarea></label>
                        <label class="row"><input type="checkbox" name="publish" value="1" /> Publish now</label>
                        <label class="row"><input type="checkbox" name="override" value="1" /> Schedule anyway if a certification has expired (logged)</label>
                        <button type="submit" class="primary small">Add shift</button>
                      </form>
                    </div>
                  </details>
                {/if}
              </div>
            {/each}
          </div>
        {/each}
        {#if s?.View !== 'month'}
          <div class="sched-foot">
            <div class="sched-who muted small">Hours and people</div>
            {#each s?.Foot ?? [] as f}
              <div class="sched-cell muted small" data-date={f.Date}>{f.Hours} h · {f.Heads} {f.Heads === 1 ? 'person' : 'people'}</div>
            {/each}
          </div>
        {/if}
      </div>
    </div>

    <!-- The right rail. On a phone it is a set of tabs under the day. -->
    <aside class="sched-rail" id="sched-rail">
      <div class="sched-railtabs" role="tablist" aria-label="Schedule panels">
        <button type="button" role="tab" aria-selected={tab === 'approve'} class={tab === 'approve' ? 'on' : ''} onclick={() => (tab = 'approve')}>Needs approval</button>
        <button type="button" role="tab" aria-selected={tab === 'clock'} class={tab === 'clock' ? 'on' : ''} onclick={() => (tab = 'clock')}>Time clock</button>
        <button type="button" role="tab" aria-selected={tab === 'mine'} class={tab === 'mine' ? 'on' : ''} onclick={() => (tab = 'mine')}>Mine</button>
        {#if manage}<button type="button" role="tab" aria-selected={tab === 'fence'} class={tab === 'fence' ? 'on' : ''} onclick={() => (tab = 'fence')}>Locations</button>{/if}
      </div>

      <section class="sched-panel" hidden={tab !== 'approve'} aria-label="Needs approval">
        <h2>Needs approval</h2>
        {#if (s?.Requests ?? []).length + (s?.TimeOffToDecide ?? []).length + (s?.Availability ?? []).length === 0}
          <p class="muted small">Nothing is waiting on you.</p>
        {/if}
        <ul class="plain">
          {#each s?.TimeOffToDecide ?? [] as t}
            <li class="sched-item" id={'r-' + t.ID}>
              <strong>{t.RequesterName}</strong> <span class="tag">Time off</span>
              <p class="small">{t.Days} working day{t.Days === 1 ? '' : 's'}: {t.StartsOn?.slice?.(0, 10)} to {t.EndsOn?.slice?.(0, 10)}</p>
              <a class="ghost small" href={'/time-off#r-' + t.ID}>Open to decide</a>
            </li>
          {/each}
          {#each s?.Requests ?? [] as q}
            {#if q.Status === 'pending'}
              <li class="sched-item" id={'q-' + q.ID}>
                <strong>{q.Requester}</strong> <span class="tag">{q.KindLabel}</span>
                <p class="small">{q.Summary}</p>
                {#if q.Other}<p class="small">for {q.Other}</p>{/if}
                {#if q.Comment}<p class="muted small">{q.Comment}</p>{/if}
                {#each q.WarnText ?? [] as w}<p class="warn small">{w}</p>{/each}
                <form method="post" action={'/schedule/requests/' + q.ID + '/decide'} class="stack">
                  <input type="hidden" name="keep_site" value={s?.SiteID} />
                  <input type="hidden" name="keep_view" value={s?.View} />
                  <input type="hidden" name="keep_d" value={s?.Anchor} />
                  <input name="note" placeholder="Comment (optional)" />
                  <div class="row">
                    <button type="submit" name="approve" value="1" class="primary small">Approve</button>
                    <button type="submit" name="approve" value="0" class="ghost small">Deny</button>
                  </div>
                </form>
              </li>
            {/if}
          {/each}
          {#each s?.Availability ?? [] as a}
            <li class="sched-item">
              <strong>{a.Person}</strong> <span class="tag">Availability</span>
              <p class="small">{a.Text}</p>
              <form method="post" action={'/schedule/availability/' + a.ID} class="row">
                <button type="submit" name="approve" value="1" class="primary small">Approve</button>
                <button type="submit" name="approve" value="0" class="ghost small">Deny</button>
              </form>
            </li>
          {/each}
        </ul>
      </section>

      <section class="sched-panel" hidden={tab !== 'clock'} aria-label="Time clock">
        <h2>Time clock</h2>
        <form method="post" action="/schedule/clock" class="stack sched-clock" data-geo="1">
          <input type="hidden" name="action" value={s?.ClockedIn ? 'out' : 'in'} />
          <input type="hidden" name="lat" value="" />
          <input type="hidden" name="lng" value="" />
          <input type="hidden" name="accuracy_m" value="" />
          <input type="hidden" name="keep_site" value={s?.SiteID} />
          <input type="hidden" name="keep_view" value={s?.View} />
          <input type="hidden" name="keep_d" value={s?.Anchor} />
          {#if !s?.ClockedIn}
            <label>Location
              <select name="site_id">
                <option value="">The location of my shift</option>
                {#each (s?.Sites ?? []).filter((x) => x.Schedulable) as x}<option value={x.ID}>{x.Name}</option>{/each}
              </select>
            </label>
          {/if}
          <button type="submit" class="primary">{s?.ClockedIn ? 'Clock out' : 'Clock in'}</button>
          <p class="muted small" data-geo-note>Your phone's location is sent with the punch. A punch away from the location is still counted and goes to your manager to look at.</p>
        </form>
        <h3>Clocked in now</h3>
        {#if (s?.NowIn ?? []).length === 0}<p class="muted small">Nobody.</p>{/if}
        <ul class="plain">
          {#each s?.NowIn ?? [] as p}
            <li class="sched-item">
              <strong>{p.Person}</strong> at {p.Site || 'no location'} since {p.InLabel}
              {#if p.Flagged}<span class="tag warn">Flagged: {p.FlagReason}</span>{/if}
              {#if p.Distance}<span class="muted small"> {p.Distance}</span>{/if}
            </li>
          {/each}
        </ul>
        {#if manage}
          <h3>Late</h3>
          {#if (s?.NowLate ?? []).length === 0}<p class="muted small">Nobody is late.</p>{/if}
          <ul class="plain">
            {#each s?.NowLate ?? [] as l}<li class="sched-item"><strong>{l.PersonName}</strong> was due {l.Label} at {l.SiteName}</li>{/each}
          </ul>
        {/if}
        {#if (s?.Flagged ?? []).length}
          <h3>Flagged punches</h3>
          <ul class="plain">
            {#each s.Flagged as p}
              <li class="sched-item">
                <strong>{p.Person}</strong> {p.InLabel}: {p.FlagReason}{p.Distance ? ' (' + p.Distance + ')' : ''}
                <form method="post" action={'/schedule/punches/' + p.EntryID + '/review'} class="inline">
                  <button type="submit" class="ghost small">Reviewed</button>
                </form>
              </li>
            {/each}
          </ul>
          <p class="small"><a href="/time/approvals">Open the hours to approve</a></p>
        {/if}
        <p class="small"><a href="/schedule/kiosk">Open the kiosk</a></p>
      </section>

      <section class="sched-panel" hidden={tab !== 'mine'} aria-label="Mine">
        <h2>My shifts</h2>
        {#if (s?.Mine ?? []).length === 0}<p class="muted small">Nothing on your schedule in the next three weeks.</p>{/if}
        <ul class="plain">
          {#each s?.Mine ?? [] as sh}
            <li class="sched-item"><strong>{sh.DayLabel}</strong>, {sh.Label} at {sh.SiteName}{sh.PositionName ? ' (' + sh.PositionName + ')' : ''}</li>
          {/each}
        </ul>
        {#if (s?.Open ?? []).length}
          <h3>Open shifts</h3>
          <ul class="plain">
            {#each s.Open as sh}
              <li class="sched-item">
                {sh.DayLabel}, {sh.Label} at {sh.SiteName}
                <form method="post" action="/schedule/requests" class="inline">
                  <input type="hidden" name="kind" value="claim" />
                  <input type="hidden" name="shift_id" value={sh.ID} />
                  <button type="submit" class="ghost small">Ask to take it</button>
                </form>
              </li>
            {/each}
          </ul>
        {/if}
        <h3>My requests</h3>
        {#if (s?.MyRequest ?? []).length === 0}<p class="muted small">None.</p>{/if}
        <ul class="plain">
          {#each s?.MyRequest ?? [] as q}
            <li class="sched-item">
              {q.KindLabel}: {q.Summary} <span class="tag">{q.Status}</span>
              {#if q.Status === 'pending' && q.Mine}
                <form method="post" action={'/schedule/requests/' + q.ID + '/cancel'} class="inline"><button type="submit" class="ghost small">Withdraw</button></form>
              {/if}
            </li>
          {/each}
        </ul>
        <h3>Swap a shift</h3>
        <form method="post" action="/schedule/requests" class="stack">
          <input type="hidden" name="kind" value="swap" />
          <label>Your shift
            <select name="shift_id" required>
              {#each s?.Mine ?? [] as sh}<option value={sh.ID}>{sh.DayLabel}, {sh.Label}</option>{/each}
            </select>
          </label>
          <label>For this shift of theirs
            <select name="other_shift_id" required>
              {#each (s?.Rows ?? []).flatMap((r) => (r.Cells ?? []).flatMap((c) => c.Shifts ?? [])).filter((x) => !x.Mine && !x.Open && !x.Draft) as x}
                <option value={x.ID}>{x.PersonName}: {x.DayLabel}, {x.Label}</option>
              {/each}
            </select>
          </label>
          <input name="comment" placeholder="Comment (optional)" />
          <button type="submit" class="ghost small">Ask to swap</button>
        </form>
        <p class="muted small">Your manager decides every swap, give-away and claim.</p>
        <h3>My availability</h3>
        <form method="post" action="/schedule/availability" class="stack">
          <input type="hidden" name="back" value="/schedule" />
          <label>Day
            <select name="weekday">
              <option value="">A one-off date range</option>
              {#each weekdays as d, i}<option value={i}>{d}</option>{/each}
            </select>
          </label>
          <div class="row">
            <label>First date <input type="date" name="starts_on" /></label>
            <label>Last date <input type="date" name="ends_on" /></label>
          </div>
          <div class="row">
            <label>From <input type="time" name="from_time" /></label>
            <label>To <input type="time" name="to_time" /></label>
          </div>
          <label>I am
            <select name="available"><option value="0">Not available</option><option value="1">Available</option></select>
          </label>
          <button type="submit" class="ghost small">Save</button>
        </form>
      </section>

      {#if manage}
        <section class="sched-panel" hidden={tab !== 'fence'} aria-label="Locations">
          <h2>Geofence</h2>
          {#if s?.Site}
            <p><strong>{s.Site.Name}</strong>{s.Site.Location ? ', ' + s.Site.Location : ''}</p>
            <svg class="sched-fence" viewBox="0 0 120 120" role="img" aria-label={'Geofence of ' + s.Site.Rules?.RadiusM + ' meters around ' + s.Site.Name}>
              <circle cx="60" cy="60" r="52" class="ring" />
              <circle cx="60" cy="60" r="3" class="pin" />
              <text x="60" y="114" text-anchor="middle">{s.Site.Rules?.RadiusM} m</text>
            </svg>
            <form method="post" action={'/schedule/sites/' + s.Site.ID} class="stack">
              <input type="hidden" name="keep_site" value={s.Site.ID} />
              <label class="row"><input type="checkbox" name="schedulable" value="1" checked={s.Site.Schedulable} /> Schedule people here</label>
              <label class="row"><input type="checkbox" name="geofence_on" value="1" checked={s.Site.Rules?.GeofenceOn} /> Geofence on</label>
              <div class="row">
                <label>Latitude <input name="lat" inputmode="decimal" value={s.Site.Rules?.Lat ?? ''} /></label>
                <label>Longitude <input name="lng" inputmode="decimal" value={s.Site.Rules?.Lng ?? ''} /></label>
              </div>
              <label>Radius, meters (25 to 1000) <input type="number" name="radius_m" min="25" max="1000" value={s.Site.Rules?.RadiusM} /></label>
              <label>Time zone <input name="timezone" placeholder="America/New_York" value={s.Site.Timezone} /></label>
              <label>Allowed Wi-Fi or public IPs, one per line
                <textarea name="allowed_ips" rows="3">{(s.Site.Rules?.AllowedIPs ?? []).join('\n')}</textarea>
              </label>
              <label>A punch passes when
                <select name="pass_rule">
                  <option value="or" selected={s.Site.Rules?.PassRule === 'or'}>it is inside the radius or on an allowed IP</option>
                  <option value="and" selected={s.Site.Rules?.PassRule === 'and'}>it is inside the radius and on an allowed IP</option>
                </select>
              </label>
              <label>The rules apply to
                <select name="applies_to">
                  <option value="in" selected={s.Site.Rules?.AppliesTo === 'in'}>clock in only</option>
                  <option value="both" selected={s.Site.Rules?.AppliesTo === 'both'}>clock in and out</option>
                </select>
              </label>
              <label>A punch outside the fence is
                <select name="outside_action">
                  <option value="flag" selected={s.Site.Rules?.OutsideAction === 'flag'}>allowed and flagged for the manager</option>
                  <option value="block" selected={s.Site.Rules?.OutsideAction === 'block'}>refused</option>
                </select>
              </label>
              <div class="row">
                <label>Earliest clock-in, minutes before the shift <input type="number" name="early_minutes" min="0" max="600" value={s.Site.Rules?.EarlyMinutes} /></label>
                <label>Auto clock-out, minutes after the shift <input type="number" name="auto_out_minutes" min="0" max="1440" value={s.Site.Rules?.AutoOutMins} /></label>
              </div>
              <button type="submit" class="primary small">Save the location</button>
            </form>
          {:else}
            <p class="muted small">Choose a location in the toolbar to set its clock-in rules.</p>
          {/if}

          <h2>Positions</h2>
          <ul class="plain">
            {#each s?.Positions ?? [] as p}
              <li class="sched-item">
                <form method="post" action={'/schedule/positions/' + p.ID} class="row">
                  <input type="color" name="color" value={p.Color} aria-label={'Color for ' + p.Name} />
                  <input name="name" value={p.Name} required aria-label="Position name" />
                  <input name="requires_document" value={p.RequiresDocument} placeholder="Certification needed" aria-label="Certification needed" />
                  <button type="submit" class="ghost small">Save</button>
                  <button type="submit" name="archive" value="1" class="ghost small">Archive</button>
                </form>
              </li>
            {/each}
          </ul>
          <form method="post" action="/schedule/positions" class="row">
            <input type="color" name="color" value="#2563eb" aria-label="Color for the new position" />
            <input name="name" placeholder="New position" required aria-label="New position" />
            <input name="requires_document" placeholder="Certification needed" aria-label="Certification needed" />
            <button type="submit" class="primary small">Add</button>
          </form>

          {#if admin}
            <h2>Rules and settings</h2>
            <form method="post" action="/schedule/settings" class="stack">
              <label>First day of the week
                <select name="week_starts">
                  {#each weekdays as d, i}<option value={i} selected={i === s?.Settings?.WeekStarts}>{d}</option>{/each}
                </select>
              </label>
              <label>Overtime over, hours a week <input type="number" name="overtime_hours" min="1" max="168" value={s?.Settings?.OvertimeHours} /></label>
              <label>Rest between shifts, hours <input type="number" name="clopening_rest_hours" min="0" max="48" value={s?.Settings?.ClopeningRestHours} /></label>
              <label class="row"><input type="checkbox" name="employees_see_all" value="1" checked={s?.Settings?.EmployeesSeeAll} /> Employees see everybody's schedule</label>
              <label class="row"><input type="checkbox" name="shift_acceptance" value="1" checked={s?.Settings?.ShiftAcceptance} /> Employees confirm or decline their shifts</label>
              <label class="row"><input type="checkbox" name="allow_drops" value="1" checked={s?.Settings?.AllowDrops} /> Employees can give shifts away</label>
              <label class="row"><input type="checkbox" name="allow_swaps" value="1" checked={s?.Settings?.AllowSwaps} /> Employees can swap shifts</label>
              <label class="row"><input type="checkbox" name="restrict_to_match" value="1" checked={s?.Settings?.RestrictToMatch} /> Offers and swaps need the same location and position</label>
              <button type="submit" class="primary small">Save the settings</button>
            </form>
            <h2>Payroll</h2>
            <form method="get" action="/schedule/gusto.csv" class="stack">
              <p class="muted small">Approved time for a pay period as the hours file Gusto imports. Hours over the weekly limit go in the overtime column.</p>
              <div class="row">
                <label>First day <input type="date" name="from" value={s?.PayFrom} required /></label>
                <label>Last day <input type="date" name="to" value={s?.PayTo} required /></label>
              </div>
              <button type="submit" class="ghost small">Download the Gusto file</button>
            </form>
          {/if}
        </section>
      {/if}
    </aside>
  </div>
</section>
