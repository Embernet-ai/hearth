// "mod+shift+z" as the key caps a person presses: Ctrl or Cmd, Shift, Z.
const NAMES: Record<string, string> = { escape: 'Esc', enter: 'Enter', delete: 'Del', backspace: 'Backspace', tab: 'Tab', arrowup: '↑', arrowdown: '↓', arrowleft: '←', arrowright: '→', ' ': 'Space', space: 'Space' };

export function keyCaps(spec: string, mac: boolean): string[] {
  return spec.split('+').map((p) => {
    const k = p.toLowerCase();
    if (k === 'mod') return mac ? 'Cmd' : 'Ctrl';
    if (k === 'alt') return mac ? 'Option' : 'Alt';
    if (k === 'shift') return 'Shift';
    return NAMES[k] ?? (p.length === 1 ? p.toUpperCase() : p);
  });
}
