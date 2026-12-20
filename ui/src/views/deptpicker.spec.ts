import { describe, expect, it } from 'vitest';
import { render } from 'svelte/server';
import { Window } from 'happy-dom';
import { draw } from './testing/draw';
import { fixture } from './testing/fixture';
import Rail from '../components/Rail.svelte';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();

describe('the department picker on My departments', () => {
  it('has a Save button for somebody who may place people, and takes effect at once', () => {
    const d = draw('deptrequest', fixture('deptrequest-pending', { DeptApplyNow: true, MyDeptRequest: null }));
    const form = d.querySelector('form[action="/departments/request"]')!;
    expect(form.querySelectorAll('input[name=space]').length).toBe(2);
    const save = form.querySelector('button[type=submit]')!;
    expect(words(save)).toBe('Save my departments');
    expect(words(form)).toContain('then save. It takes effect at once');
    expect(form.querySelector('#note')).toBeNull(); // nobody to write a note to
  });

  it('has a Send request button, and a note, for everybody else', () => {
    const d = draw('deptrequest', fixture('deptrequest-pending', { DeptApplyNow: false, MyDeptRequest: null }));
    const form = d.querySelector('form[action="/departments/request"]')!;
    expect(words(form.querySelector('button[type=submit]')!)).toBe('Send request');
    expect(form.querySelector('#note')).not.toBeNull();
  });

  it('ticks the departments a person is already in', () => {
    const d = draw('deptrequest', fixture('deptrequest-pending', { DeptApplyNow: true, MyDepartments: [{ ID: 'e1', Name: 'Engineering' }], MyDeptRequest: null }));
    const boxes = [...d.querySelectorAll('input[name=space]')] as HTMLInputElement[];
    expect(boxes.map((b) => b.hasAttribute('checked'))).toEqual([true, false]);
  });
});

describe('the Departments panel', () => {
  const tree = [
    { ID: 'eng', Name: 'Engineering', Documents: 1, Open: true,
      Children: [
        { ID: 'wt', Name: 'White Team', Documents: 3, Children: [{ ID: 'sp', Name: 'Standard Products' }] },
        { ID: 'rt', Name: 'Red Team' },
      ] },
    { ID: 'sal', Name: 'Sales', Documents: 9 },
  ];
  const drawRail = () => {
    const { body } = render(Rail as any, { props: { pg: { Path: '/', Identity: { PrincipalID: 'p1', DisplayName: 'Pat' }, Org: tree, Can: {} }, open: false, onSignOut: () => {} } });
    const win = new Window();
    win.document.body.innerHTML = body;
    return win.document as unknown as Document;
  };

  it('is one flat list of departments: no tree, no folders, no + on a row', () => {
    const d = drawRail();
    const group = [...d.querySelectorAll('details.orgnode')].find((e) => e.querySelector(':scope > summary .navgroup')?.textContent === 'Departments')!;
    expect(group.querySelector('details')).toBeNull();
    expect(group.querySelector('.addfolder, .chev, .orgrow')).toBeNull();
    expect([...group.querySelectorAll('a.navitem.dept')].map((a) => a.getAttribute('title'))).toEqual(['Engineering', 'Sales']);
    expect(words(d.body)).not.toContain('Spaces');
  });

  it('keeps each department\'s link and document count, and lights the one you are in', () => {
    const d = drawRail();
    const rows = [...d.querySelectorAll('a.navitem.dept')].map((a) => [a.getAttribute('title'), a.getAttribute('href'), words(a.querySelector('.ncount') ?? a.ownerDocument.createElement('i')), a.classList.contains('on')]);
    expect(rows).toEqual([
      ['Engineering', '/documents?space=eng', '1', true],
      ['Sales', '/documents?space=sal', '9', false],
    ]);
  });
});
