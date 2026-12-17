// A file or image on the clipboard goes to the upload the page offers: the file field in the form the person is in, else the first
// one the page has that takes the file. The field is filled the way choosing the file would fill it and told it changed, so a form
// that sends on choosing (the quick upload forms) sends, and one with a Save button waits for it.
import { accepts } from './kbd';

export function fileInputFor(root: ParentNode, files: File[]): HTMLInputElement | null {
  const all = Array.from(root.querySelectorAll<HTMLInputElement>('input[type=file]')).filter(
    (i) => !i.disabled && !i.closest('[hidden]') && files.every((f) => accepts(i.accept, f)),
  );
  if (!all.length) return null;
  const mine = document.activeElement?.closest?.('form');
  const inForm = mine ? all.filter((i) => i.form === mine) : [];
  const pool = inForm.length ? inForm : all;
  // A camera-only field is for taking a picture; a pasted file goes to the plain one if there is one.
  const plain = pool.filter((i) => !i.hasAttribute('capture'));
  const many = files.length > 1 ? (plain.length ? plain : pool).filter((i) => i.multiple) : [];
  return (many[0] ?? plain[0] ?? pool[0]) || null;
}

export function fillInput(input: HTMLInputElement, files: File[]): void {
  const dt = new DataTransfer();
  for (const f of input.multiple ? files : files.slice(0, 1)) dt.items.add(f);
  input.files = dt.files;
  input.dispatchEvent(new Event('input', { bubbles: true }));
  input.dispatchEvent(new Event('change', { bubbles: true }));
}

// The disclosure widgets that act as small menus and popovers (row edit forms, the people picker, the More menus, the reaction picker,
// the export menu). Each one that opens takes an Escape layer, so Escape shuts it and focus goes back to its summary. Folds, the side
// panel groups and notes are content, not popovers, and are left as they are.
export const POPOVER_DETAILS = 'details.rowedit, details.whopick, details.toolmore, details.more, details.moremenu, details.moretypes, details.timeoff-change, details.inline';
