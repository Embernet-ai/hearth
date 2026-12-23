// Where a popover goes so it is whole inside the window: on the side of its button with room, shrunk to the room when neither side
// has enough, lined up with the button and pulled in from the edges. The answer is fixed-position coordinates, so a scrolling list or
// a clipped box around the button never cuts it off and the page never has to scroll to reach it.
export interface Anchor { top: number; bottom: number; left: number; right: number }
export interface Placed { top: number; left: number; width: number; height: number; side: 'above' | 'below' }
export type Align = 'start' | 'end' | 'center';

export function placePicker(a: Anchor, vw: number, vh: number, prefer: 'above' | 'below', want = { w: 360, h: 420 }, align: Align = prefer === 'below' ? 'end' : 'start', margin = 8, gap = 6): Placed {
  const width = Math.min(want.w, vw - margin * 2);
  const above = a.top - gap - margin;
  const below = vh - a.bottom - gap - margin;
  const other = prefer === 'above' ? 'below' : 'above';
  const roomOf = (s: 'above' | 'below') => (s === 'above' ? above : below);
  let side: 'above' | 'below' = prefer;
  if (roomOf(prefer) < want.h) side = roomOf(other) >= want.h ? other : above >= below ? 'above' : 'below';
  const height = Math.min(want.h, Math.max(120, Math.min(roomOf(side), vh - margin * 2)));
  let top = side === 'above' ? a.top - gap - height : a.bottom + gap;
  top = Math.max(margin, Math.min(top, vh - margin - height));
  let left = align === 'end' ? a.right - width : align === 'center' ? (a.left + a.right) / 2 - width / 2 : a.left;
  left = Math.max(margin, Math.min(left, vw - margin - width));
  return { top, left, width, height, side };
}
