<script lang="ts">
  // One face for one person, the same everywhere: the picture they set once, or their initials on a colour of their name. The address is
  // Hearth's own for that person (/people/{id}/avatar); the same picture is what Vord hands every other app as the `picture` claim.
  let { id = '', name = '', cls = '', style = '' }: { id?: string; name?: string; cls?: string; style?: string } = $props();
  let bad = $state(false);
  const initials = (n: string) => (n || '?').split(/\s+/).filter(Boolean).map((x) => x[0]).slice(0, 2).join('').toUpperCase() || '?';
  const hue = (n: string) => { let h = 0; for (const c of n || '?') h = (h * 31 + c.codePointAt(0)!) % 360; return h; };
  const tint = $derived(style || `background: color-mix(in srgb, hsl(${hue(name)} 70% 50%) 28%, var(--panel)); color: var(--fg)`);
</script>

{#if id && !bad}
  <img class={'av face ' + cls} src={'/people/' + id + '/avatar'} alt="" loading="lazy" decoding="async" onerror={() => (bad = true)} />
{:else}
  <span class={'av ' + cls} style={tint} aria-hidden="true">{initials(name)}</span>
{/if}
