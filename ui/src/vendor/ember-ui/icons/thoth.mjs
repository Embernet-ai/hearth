// Thoth's mark, the Moon Pen (Patrick's pick, 2026-12-24): a disc with a pen cut out of it. The official art is the two SVG files beside this one
// (thoth-mark.svg for light, thoth-mark-white.svg for dark); this file carries the same geometry for apps that draw it inline. Never redraw or recolor it.
export const THOTH_MARK = {
  viewBox: '0 0 64 64',
  disc: { cx: 32, cy: 32, r: 29 },
  cut: ['M17 49L43 14', 'M43 14L50 10L47 22Z'],
  dot: { cx: 40, cy: 44, r: 4 },
  ink: '#121722',
  white: '#F2F4F7'
};
