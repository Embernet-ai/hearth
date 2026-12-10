<script lang="ts">
  // @ts-nocheck
  let { pg }: { pg: any; onEnv?: any } = $props();
  const p: any = $derived(pg?.Scheduling);
  const pr: any = $derived(p?.Profile);
  const manage = $derived(!!p?.Caps?.Manage);
  const admin = $derived(!!p?.Caps?.Admin);
  const post = $derived('/people/' + pr?.PersonID + '/scheduling');
</script>

<section class="card scheduling">
  <h1>{pr?.PersonName}</h1>
  <nav class="tabs" aria-label="Profile">
    <a href={'/people/' + pr?.PersonID}>Profile</a>
    <a href={post} class="on" aria-current="page">Scheduling &amp; time</a>
  </nav>
  {#if pg?.Message}<p class="ok">{pg.Message}</p>{/if}
  {#if p?.Message}<p class="ok">{p.Message}</p>{/if}

  <h2>Work</h2>
  <form method="post" action={post} class="stack">
    <input type="hidden" name="section" value="work" />
    <fieldset disabled={!manage}>
      <legend>Positions</legend>
      {#each p?.Positions ?? [] as x}
        <label class="row"><input type="checkbox" name="position_id" value={x.ID} checked={!!p?.HeldPos?.[x.ID]} /> {x.Name}</label>
      {/each}
    </fieldset>
    <fieldset disabled={!manage}>
      <legend>Locations</legend>
      {#each (p?.Sites ?? []).filter((x) => x.Schedulable) as x}
        <label class="row"><input type="checkbox" name="site_id" value={x.ID} checked={!!p?.HeldSite?.[x.ID]} /> {x.Name}</label>
      {/each}
    </fieldset>
    {#if admin}
      <fieldset>
        <legend>Managers to notify (none picked means their approver and department managers)</legend>
        <input type="hidden" name="with_notify" value="1" />
        {#each p?.Managers ?? [] as x}
          <label class="row"><input type="checkbox" name="notify_id" value={x.ID} checked={!!p?.HeldNotify?.[x.ID]} /> {x.Name}</label>
        {/each}
      </fieldset>
    {/if}
    {#if manage}<div class="row"><button type="submit" class="primary small">Save</button></div>{/if}
  </form>

  <h2>Pay and the time clock</h2>
  <form method="post" action={post} class="stack">
    <input type="hidden" name="section" value="pay" />
    <fieldset disabled={!admin}>
      <label>Pay type
        <select name="pay_type">
          <option value="hourly" selected={pr?.PayType === 'hourly'}>Hourly</option>
          <option value="salary" selected={pr?.PayType === 'salary'}>Salary</option>
        </select>
      </label>
      <label>Default hourly rate <input name="rate" inputmode="decimal" value={p?.RatePerHour} placeholder="18.50" /></label>
      <label>Hire date <input type="date" name="hire_date" value={p?.HireDate} /></label>
      <label>Employee ID <input name="employee_number" value={pr?.EmployeeNumber} /></label>
      <label class="row"><input type="checkbox" name="hidden_from_schedule" value="1" checked={pr?.HiddenFromSchedule} /> Hide from the schedule</label>
      <label class="row"><input type="checkbox" name="geofence_exempt" value="1" checked={pr?.GeofenceExempt} /> Exempt from the geofence</label>
    </fieldset>
    {#if admin}<div class="row"><button type="submit" class="primary small">Save</button></div>{/if}
  </form>

  {#if admin || p?.Self}
    <h3>Wages by position</h3>
    {#if (p?.Pay ?? []).length === 0}<p class="muted small">No wages by position. The default rate above applies.</p>{/if}
    <ul class="plain">
      {#each p?.Pay ?? [] as w}
        <li class="sched-item">
          ${w.Rate} an hour{w.PositionName ? ' as ' + w.PositionName : ' for any position'}, from {w.From}
          {#if admin}
            <form method="post" action={post} class="inline">
              <input type="hidden" name="section" value="wage-remove" /><input type="hidden" name="wage_id" value={w.ID} />
              <button type="submit" class="ghost small">Remove</button>
            </form>
          {/if}
        </li>
      {/each}
    </ul>
    {#if admin}
      <form method="post" action={post} class="row">
        <input type="hidden" name="section" value="wage" />
        <label>Position
          <select name="position_id"><option value="">Any position</option>{#each p?.Positions ?? [] as x}<option value={x.ID}>{x.Name}</option>{/each}</select>
        </label>
        <label>Rate <input name="rate" inputmode="decimal" required /></label>
        <label>From <input type="date" name="effective_from" required /></label>
        <button type="submit" class="ghost small">Add a wage</button>
      </form>
    {/if}
  {/if}

  <h3>Kiosk PIN</h3>
  <p class="muted small">{pr?.HasKioskPIN ? 'A PIN is set.' : 'No PIN yet.'} It is stored hashed and clocks you in on a shared tablet at a location's own network.</p>
  {#if p?.Self || admin}
    <form method="post" action={post} class="row">
      <input type="hidden" name="section" value="pin" />
      <label>New PIN (4 to 8 digits) <input name="pin" inputmode="numeric" pattern={'[0-9]{4,8}'} autocomplete="off" required /></label>
      <button type="submit" class="ghost small">Set the PIN</button>
    </form>
  {/if}

  <h2>Availability</h2>
  <ul class="plain">
    {#each p?.Avail ?? [] as a}
      <li class="sched-item">
        {a.Text} <span class="tag">{a.Status}</span>
        <form method="post" action={'/schedule/availability/' + a.ID} class="inline">
          <input type="hidden" name="back" value={post} />
          {#if a.Pending && manage}<button type="submit" name="approve" value="1" class="primary small">Approve</button>
            <button type="submit" name="approve" value="0" class="ghost small">Deny</button>{/if}
          <button type="submit" name="remove" value="1" class="ghost small">Remove</button>
        </form>
      </li>
    {/each}
  </ul>
  <form method="post" action="/schedule/availability" class="stack">
    <input type="hidden" name="person_id" value={pr?.PersonID} />
    <input type="hidden" name="back" value={post} />
    <div class="row">
      <label>Day
        <select name="weekday">
          <option value="">A one-off date range</option>
          {#each p?.Weekdays ?? [] as d, i}<option value={i}>{d}</option>{/each}
        </select>
      </label>
      <label>First date <input type="date" name="starts_on" /></label>
      <label>Last date <input type="date" name="ends_on" /></label>
    </div>
    <div class="row">
      <label>From <input type="time" name="from_time" /></label>
      <label>To <input type="time" name="to_time" /></label>
      <label>Is <select name="available"><option value="0">Not available</option><option value="1">Available</option></select></label>
      <button type="submit" class="ghost small">Add</button>
    </div>
  </form>

  <h2>Time off</h2>
  <p>Requests and the balance are on the <a href="/time-off">Time off</a> page.</p>

  <h2>Preferences</h2>
  <form method="post" action={post} class="stack">
    <input type="hidden" name="section" value="prefs" />
    <label>Preferred hours a week <input type="number" name="hours_per_week" min="0" max="168" value={Math.round((pr?.MinutesPerWeek ?? 0) / 60)} /></label>
    <label>Shift alarm, minutes before <input type="number" name="shift_alarm_minutes" min="0" max="1440" value={pr?.ShiftAlarmMinutes} /></label>
    <label>Shift alarm by
      <select name="shift_alarm_channel">
        {#each ['email', 'push', 'both', 'off'] as c}<option value={c} selected={pr?.ShiftAlarmChannel === c}>{c}</option>{/each}
      </select>
    </label>
    {#if p?.Self || admin}<div class="row"><button type="submit" class="primary small">Save</button></div>{/if}
  </form>

  <h2>Documents</h2>
  <ul class="plain">
    {#each p?.Docs ?? [] as d}
      <li class="sched-item">
        <strong>{d.Name}</strong>{d.Description ? ': ' + d.Description : ''}
        {#if d.Expires}<span class={'tag' + (d.Expired ? ' warn' : '')}>{d.Expired ? 'Expired ' : 'Expires '}{d.Expires}</span>{/if}
        {#if d.FileKey}<a class="small" href={'/files/' + d.FileKey}>Open the file</a>{/if}
        {#if manage}
          <form method="post" action={post} class="inline">
            <input type="hidden" name="section" value="document-remove" /><input type="hidden" name="document_id" value={d.ID} />
            <button type="submit" class="ghost small">Remove</button>
          </form>
        {/if}
      </li>
    {/each}
  </ul>
  {#if manage}
    <form method="post" action={post} class="stack">
      <input type="hidden" name="section" value="document" />
      <div class="row">
        <label>Name <input name="name" placeholder="CPR certification" required /></label>
        <label>Expires <input type="date" name="expires_on" /></label>
        <label>File id <input name="file_key" placeholder="Optional" /></label>
      </div>
      <label>Description <input name="description" /></label>
      <button type="submit" class="ghost small">Add a document</button>
    </form>
  {/if}

  {#if manage && !p?.Self}
    <h2>Private notes</h2>
    <form method="post" action={post} class="stack">
      <input type="hidden" name="section" value="notes" />
      <textarea name="body" rows="4" aria-label="Private notes">{pr?.Notes}</textarea>
      <p class="muted small">Admins read every note and managers read the notes on the people they approve for. The person never sees them.</p>
      <button type="submit" class="ghost small">Save the note</button>
    </form>
  {/if}

  <h2>Attendance, last 90 days</h2>
  <ul class="plain sched-kpis">
    <li><span>Late</span><strong>{pr?.Attendance?.Late}</strong></li>
    <li><span>No-show</span><strong>{pr?.Attendance?.NoShow}</strong></li>
    <li><span>Sick callouts</span><strong>{pr?.Attendance?.SickCallouts}</strong></li>
    <li><span>Flagged punches</span><strong>{pr?.Attendance?.Flagged}</strong></li>
  </ul>
</section>
