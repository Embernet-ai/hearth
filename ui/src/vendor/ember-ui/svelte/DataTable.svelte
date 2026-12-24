<script lang="ts" module>
  export type Column<R> = { key: keyof R & string; label: string; num?: boolean; sortable?: boolean; cell?: Snippet<[R]> };
</script>
<script lang="ts" generics="Row extends Record<string, unknown>">
  import type { Snippet } from 'svelte';
  import EmptyState from './EmptyState.svelte';
  import Skeleton from './Skeleton.svelte';
  let { columns, rows, loading = false, error = '', emptyTitle = 'Nothing here yet', emptyText = '', sort = $bindable<{ key: string; dir: 'ascending' | 'descending' } | null>(null), actions, rowKey }: {
    columns: Column<Row>[]; rows: Row[]; loading?: boolean; error?: string; emptyTitle?: string; emptyText?: string;
    sort?: { key: string; dir: 'ascending' | 'descending' } | null; actions?: Snippet<[Row]>; rowKey?: (r: Row) => string;
  } = $props();
  function toggle(c: Column<Row>) {
    if (!c.sortable) return;
    sort = sort?.key === c.key && sort.dir === 'ascending' ? { key: c.key, dir: 'descending' } : { key: c.key, dir: 'ascending' };
  }
  const shown = $derived.by(() => {
    if (!sort) return rows;
    const { key, dir } = sort;
    return [...rows].sort((a, b) => (String(a[key]).localeCompare(String(b[key]), undefined, { numeric: true })) * (dir === 'ascending' ? 1 : -1));
  });
</script>
<div class="en-tablewrap">
  <table class="en-table">
    <thead><tr>
      {#each columns as c}<th class={c.num ? 'is-num' : ''} aria-sort={c.sortable ? (sort?.key === c.key ? sort.dir : 'none') : undefined} onclick={() => toggle(c)}>{c.label}</th>{/each}
      {#if actions}<th></th>{/if}
    </tr></thead>
    <tbody>
      {#if loading}
        {#each [0, 1, 2, 3] as i (i)}<tr>{#each columns as c}<td><Skeleton width="70%" /></td>{/each}{#if actions}<td></td>{/if}</tr>{/each}
      {:else if !error && shown.length}
        {#each shown as r (rowKey ? rowKey(r) : r)}
          <tr>
            {#each columns as c}<td class={c.num ? 'is-num' : ''}>{#if c.cell}{@render c.cell(r)}{:else}{r[c.key]}{/if}</td>{/each}
            {#if actions}<td class="is-num"><span class="en-rowact">{@render actions(r)}</span></td>{/if}
          </tr>
        {/each}
      {/if}
    </tbody>
  </table>
  {#if error}<EmptyState error title="Could not load this table" text={error} />
  {:else if !loading && !shown.length}<EmptyState title={emptyTitle} text={emptyText} />{/if}
</div>
