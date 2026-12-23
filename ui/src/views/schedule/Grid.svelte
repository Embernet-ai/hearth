<script lang="ts">
  // @ts-nocheck
  // The schedule: week, day or month, with the numbers behind it. Drag a shift to another day or person; click one to change it.
  import { href } from './lib';
  import Toolbar from './Toolbar.svelte';
  import ShiftDetail from './ShiftDetail.svelte';
  import AddShift from './AddShift.svelte';
  let { s, pg }: { s: any; pg: any } = $props();
  const manage = $derived(!!s?.Caps?.Manage);
  const admin = $derived(!!s?.Caps?.Admin);
  const k = $derived(s?.KPI);
  const go = (over: Record<string, string>) => href(s, '/schedule', over);
</script>

<Toolbar {s} {pg} />

<!-- The KPI strip: each tile goes to the list behind its number. -->
{#if manage && k}
  <ul class="plain sched-kpis" aria-label="This view in numbers">
    <li><a href={go({ filter: '' })}><span>Scheduled hours</span><strong>{s.KPIHours}</strong></a></li>
    <li><a href={go({ filter: '' })}><span>Shifts</span><strong>{k.Shifts}</strong></a></li>
    {#if admin}<li><span>Est. labor</span><strong>${s.KPILabor}{k.LaborUnknown ? '+' : ''}</strong></li>{/if}
    <li><a href={go({ filter: 'overtime' })}><span>Overtime hours</span><strong>{s.KPIOvertime}</strong></a></li>
    <li><a href={go({ filter: 'open' })}><span>Open shifts</span><strong>{k.OpenShifts}</strong></a></li>
    <li><a href={href(s, '/schedule/approvals')}><span>Pending requests</span><strong>{k.PendingReqs + (s?.TimeOffToDecide?.length ?? 0)}</strong></a></li>
    <li><a href={href(s, '/schedule/clock')}><span>Clocked in now</span><strong>{k.ClockedIn}</strong></a></li>
    <li><a href={go({ filter: 'unpublished' })}><span>Unpublished</span><strong>{k.Unpublished}</strong></a></li>
  </ul>
  {#if s?.Filter}<p class="muted small">Showing {s.Filter} only. <a href={go({ filter: '' })}>Show everything</a></p>{/if}
{/if}

<div class="sched-main">
  <!-- One day at a time on a phone: the day picker. -->
  <nav class="sched-daytabs" aria-label="Days">
    {#each s?.Days ?? [] as d}
      <a href={go({ d: d.Date, view: s?.View === 'month' ? 'week' : s?.View })} class={d.Selected ? 'on' : ''}>{d.Short}</a>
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
            {#each cell.Off ?? [] as o}<span class="sched-off" title="Approved time off">{s?.View === 'month' ? o + ' out' : o}</span>{/each}
            {#each cell.Shifts ?? [] as sh}
              <details class={'sched-chip' + (sh.Draft ? ' draft' : '') + (sh.Open ? ' open' : '') + (sh.Mine ? ' mine' : '')} id={'s-' + sh.ID} data-shift={sh.ID} draggable={manage ? 'true' : 'false'}
                style={'--chip:' + sh.PositionColor}>
                <summary>
                  <span class="sched-time">{sh.Label}</span>
                  <span class="sched-meta">{sh.Open ? 'Open' : sh.PersonName}{sh.PositionName ? ' · ' + sh.PositionName : ''}</span>
                </summary>
                <ShiftDetail {s} {sh} />
              </details>
            {/each}
            {#if manage && s?.View !== 'month'}
              <details class="sched-add">
                <summary aria-label={'Add a shift on ' + cell.Date}>+</summary>
                <AddShift {s} date={cell.Date} rowKey={row.Key} />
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
  <ul class="plain sched-legend" aria-label="What the colors mean">
    <li><i class="k-today"></i>Today</li>
    <li><i></i>Shift, in its position color</li>
    <li><i class="k-draft"></i>Unpublished</li>
    <li><i class="k-open"></i>Open, needs someone</li>
    <li><i class="k-off"></i>Approved time off</li>
  </ul>
</div>
