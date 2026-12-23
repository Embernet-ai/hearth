import { describe, expect, test } from 'vitest';
import { draw, text } from './testing/draw';
import { fixture } from './testing/fixture';

const col = (c: string) => ({ Column: c });
const cell = (t: string, o: Record<string, unknown> = {}) => ({ Text: t, ...o });
const row = (id: string, title: string, status: string, extra: Record<string, unknown> = {}) => ({
  Doc: { ID: id, Title: title, Task: { Status: status } },
  Cells: [cell(title, { Link: true }), cell('task', { Class: 'tag' }), cell(status, { Class: 'status ' + status }), cell('High', { Class: 'prio p2' }), cell('22 Dec 2026', { Muted: true })],
  ...extra,
});
const base = {
  Kind: 'task', Heading: 'Tasks', GroupBy: 'status', Statuses: ['todo', 'in_progress', 'blocked', 'done', 'cancelled'], ViewKind: 'table',
  Columns: [col('title'), col('kind'), col('status'), col('priority'), col('due')], Total: 3, Shown: 3,
  GroupedTable: [
    { Value: 'todo', Label: 'To do', Rows: [row('a', 'Replace the guard', 'todo'), row('b', 'Order the encoder', 'todo', { Children: 2 })] },
    { Value: 'in_progress', Label: 'In progress', Rows: [row('c', 'Tune the oven', 'in_progress')] },
    { Value: 'blocked', Label: 'Blocked', Rows: [] },
  ],
};

describe('the task list', () => {
  const d = draw('documents', fixture('documents-dept', base));

  test('one header, one quick add, no box or Add button per group', () => {
    expect(d.querySelectorAll('table.tl-head thead tr').length).toBe(1);
    expect(d.querySelectorAll('.tl-body thead').length).toBe(0);
    expect(d.querySelectorAll('form.quickadd').length).toBe(1);
    expect(d.querySelectorAll('tr.addrow').length).toBe(0);
  });

  test('groups fold, carry a count, and an empty group is not drawn', () => {
    const g = [...d.querySelectorAll('details.tablegroup')];
    expect(g.map((x) => x.getAttribute('data-value'))).toEqual(['todo', 'in_progress']);
    expect(g[0].querySelector('summary .gcount')?.textContent).toBe('2');
  });

  test('status and kind are not repeated in every row of a status-grouped task list', () => {
    expect([...d.querySelectorAll('table.tl-head th')].map((t) => t.textContent?.trim())).toEqual(['Title', 'Priority', 'Due', '']);
  });

  test('the emoji eye is gone: a side panel icon button shows on hover and a row click opens the quick view', () => {
    expect(text(d)).not.toContain('\u{1F441}');
    const b = d.querySelector('tr[data-doc="a"] button.peekbtn')!;
    expect(b.getAttribute('popovertarget')).toBe('taskpanel');
    expect(b.querySelector('svg')).not.toBeNull();
    expect(b.getAttribute('aria-label')).toContain('Replace the guard');
  });

  test('every row has a done box, a title link and the subtask toggle where there are subtasks', () => {
    expect(d.querySelectorAll('tr[data-doc] button.donebox').length).toBe(3);
    expect(d.querySelector('tr[data-doc="a"] a.tl-link')?.getAttribute('href')).toBe('/documents/a');
    expect(d.querySelector('tr[data-doc="b"] [data-subtasks="b"]')).not.toBeNull();
  });

  test('exactly one row is a tab stop, so the arrow keys have a place to start', () => {
    expect([...d.querySelectorAll('tr[data-doc]')].filter((r) => (r as HTMLElement).tabIndex === 0).length).toBe(1);
  });

  test('every task row has a select box, each group and the header have one, and no bulk bar shows until something is selected', () => {
    expect(d.querySelectorAll('tr[data-doc] input.selbox[data-sel]').length).toBe(3);
    expect(d.querySelectorAll('details.tablegroup > summary input.selbox').length).toBe(2);
    expect(d.querySelectorAll('table.tl-head input.selbox').length).toBe(1);
    expect(d.querySelector('.bulkbar')).toBeNull();
  });

  test('the toolbar keeps every control', () => {
    for (const t of ['Filter', 'Group by', 'Columns', 'Sort', 'Show closed', 'Save view']) expect(text(d)).toContain(t);
    expect(d.querySelector('button[popovertarget="pop-filter"]')?.textContent?.trim()).toBe('Filter');
  });
});

describe('a list that is not grouped by status', () => {
  const d = draw('documents', fixture('documents-dept', { ...base, GroupBy: 'priority' }));
  test('keeps its Status column', () => {
    expect([...d.querySelectorAll('table.tl-head th')].map((t) => t.textContent?.trim())).toContain('Status');
  });
});

describe('an empty task list', () => {
  const d = draw('documents', fixture('documents-dept', { ...base, GroupedTable: [{ Value: 'todo', Label: 'To do', Rows: [] }], Total: 0, Shown: 0 }));
  test('says so and still offers the quick add', () => {
    expect(d.querySelector('.tl-empty')?.textContent).toContain('No tasks here yet');
    expect(d.querySelector('form.quickadd')).not.toBeNull();
  });
});

describe('the viewing picker on the task list', () => {
  const viewing = {
    Label: 'Me',
    Options: [
      { Label: 'Me', Href: '/tasks?f=assignee%3Ais%3Ame1', On: true },
      { Label: 'Everyone', Href: '/tasks?who=all', On: false },
      { Label: 'Ana Field', Href: '/tasks?f=assignee%3Ais%3Aana1', On: false },
    ],
  };
  test('an admin sees it, defaulting to Me, with a link to everyone and to each person', () => {
    const d = draw('documents', fixture('documents-dept', { ...base, Viewing: viewing }));
    expect(d.querySelector('button[data-viewing]')?.textContent?.trim()).toBe('Viewing: Me');
    const links = [...d.querySelectorAll('#pop-viewing a.chip')];
    expect(links.map((a) => a.textContent?.trim())).toEqual(['Me', 'Everyone', 'Ana Field']);
    expect(links[0].className).toContain('on');
    expect(links[1].getAttribute('href')).toBe('/tasks?who=all');
  });
  test('anybody else sees no picker', () => {
    const d = draw('documents', fixture('documents-dept', base));
    expect(d.querySelector('button[data-viewing]')).toBeNull();
    expect(d.querySelector('#pop-viewing')).toBeNull();
  });
});

test('a task just added from the list is named, with a way into it', () => {
  const d = draw('documents', fixture('documents-dept', { ...base, Added: { ID: 'abc-1', Title: 'PLC migration' } }));
  const line = d.querySelector('p[data-added]')!;
  expect(line.textContent).toContain('PLC migration');
  expect(line.querySelector('a')!.getAttribute('href')).toBe('/documents/abc-1');
  expect(draw('documents', fixture('documents-dept', base)).querySelector('p[data-added]')).toBeNull();
});

describe('the hidden view form that Group by, Columns and Sort submit', () => {
  test('keeps Everyone, so changing the sort does not drop a person back to Me', () => {
    const d = draw('documents', fixture('documents-dept', { ...base, Query: { ...(base as any).Query, Everyone: true } }));
    expect(d.querySelector('#viewform input[name="who"]')?.getAttribute('value')).toBe('all');
  });
  test('keeps the person an all-documents list is narrowed to', () => {
    const d = draw('documents', fixture('documents-dept', { ...base, Query: { ...(base as any).Query, TaskAssignee: 'me1' } }));
    expect(d.querySelector('#viewform input[name="tasksof"]')?.getAttribute('value')).toBe('me1');
  });
});

describe('the Filter popover on a list with many custom fields', () => {
  const sel = (key: string, label: string, options: string[]) => ({ Key: key, Label: label, DataType: 'select', Options: options });
  const defs = [sel('a', 'Payment Status', ['Pending', 'Paid']), sel('b', 'Payment Status', ['Pending', 'Paid']), sel('c', 'Plan', ['Business']), { Key: 'd', Label: 'Notes', DataType: 'text', Options: [] }];
  const d = draw('documents', fixture('documents-dept', { ...base, PropDefs: defs }));
  test('keeps custom fields behind one summary, each field once, so status and the rest stay reachable', () => {
    const det = d.querySelector('#pop-filter details.propfilters');
    expect(det).not.toBeNull();
    expect(det?.querySelector('summary')?.textContent).toContain('Custom fields (2)');
    expect([...det!.querySelectorAll('p.propname')].map((p) => p.textContent?.trim())).toEqual(['Payment Status', 'Plan']);
    expect(d.querySelector('#pop-filter')?.getAttribute('style')).toContain('overflow-y:auto');
  });
});

describe('a long task list', () => {
  test('offers to read more rows', () => {
    const d = draw('documents', fixture('documents-dept', { ...base, Total: 900, Shown: 100, MoreHref: '/tasks?limit=200' }));
    expect(d.querySelector('a[data-more-rows]')?.getAttribute('href')).toBe('/tasks?limit=200');
  });
  test('says nothing when everything is showing', () => {
    expect(draw('documents', fixture('documents-dept', base)).querySelector('a[data-more-rows]')).toBeNull();
  });
});
