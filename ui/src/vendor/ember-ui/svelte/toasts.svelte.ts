export type Toast = { id: number; tone: 'info' | 'ok' | 'warn' | 'crit'; text: string };
let next = 1;
export const toasts = $state<{ list: Toast[] }>({ list: [] });
export function toast(text: string, tone: Toast['tone'] = 'info', ms = 5000) {
  const id = next++;
  toasts.list.push({ id, tone, text });
  if (ms > 0) setTimeout(() => dismiss(id), ms);
  return id;
}
export function dismiss(id: number) {
  const i = toasts.list.findIndex((t) => t.id === id);
  if (i >= 0) toasts.list.splice(i, 1);
}
