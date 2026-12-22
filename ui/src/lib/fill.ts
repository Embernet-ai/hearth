/**
 * Every screen reads the width of the window and fills it, with the same even gutter, instead of sitting in a centered column
 * (Patrick 2026-12-21 and again 2026-12-22: "fix all of that dead space centering shit"). The default is to fill: a new page is wide
 * without anybody remembering to add it to a list. Only the screens drawn as a single small door, a one-question form or a
 * full-screen kiosk keep a narrow column, because a form that stretches across a monitor is the dead space this rule removes.
 */
export const NARROW = new Set(['setpassword', 'passwordlink', 'setup', 'kiosk']);
export const fills = (template: string) => !NARROW.has(template);
