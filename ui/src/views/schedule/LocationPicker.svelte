<script lang="ts">
  // @ts-nocheck
  // Where a location is and how far its fence reaches. Search for the address and the pin drops there, drag the pin or click
  // the map to move it, drag the handle on the circle (or type a number) to size the fence, and the time zone fills in from
  // the pin. The map, the address search and the time zone all come from Hearth's own geo service (/geo/...), so nothing
  // here calls an outside server. The latitude and longitude stay typeable, and the static ring below stands in when the map
  // cannot load.
  import { onMount, onDestroy } from 'svelte';
  import { circle, clampRadius, distanceM, eastOf, fixed, parsePin, DEFAULT_RADIUS, MIN_RADIUS, MAX_RADIUS } from './geo';

  let {
    lat = $bindable(''),
    lng = $bindable(''),
    radius = $bindable(DEFAULT_RADIUS),
    timezone = $bindable(''),
    address = $bindable(''),
    errors = {},
    name = '',
  }: { lat?: any; lng?: any; radius?: any; timezone?: string; address?: string; errors?: Record<string, string>; name?: string } = $props();

  let mapEl: HTMLDivElement;
  let state = $state<'loading' | 'ready' | 'off'>('loading');
  let q = $state('');
  let results = $state<any[]>([]);
  let searching = $state(false);
  let searchNote = $state('');
  let addressAuto = false;
  let tzManual = false;
  let timer: any;
  let map: any, ml: any, pin: any, handle: any;

  const zones = (() => {
    try {
      return (Intl as any).supportedValuesOf('timeZone') as string[];
    } catch {
      return ['America/New_York', 'America/Chicago', 'America/Denver', 'America/Phoenix', 'America/Los_Angeles'];
    }
  })();
  const zoneList = $derived(timezone && !zones.includes(timezone) ? [timezone, ...zones] : zones);
  const center = $derived(parsePin(lat, lng));
  const r = $derived(clampRadius(Number(radius)));

  function fenceGeoJSON() {
    return center ? circle(center, r) : { type: 'FeatureCollection', features: [] };
  }

  function sync() {
    if (state !== 'ready' || !map) return;
    map.getSource('fence')?.setData(fenceGeoJSON());
    if (center) {
      if (!pin) {
        pin = new ml.Marker({ draggable: true, color: '#d92d20' }).setLngLat(center).addTo(map);
        pin.getElement().setAttribute('aria-label', 'Location pin, drag to move');
        pin.on('dragend', () => {
          const p = pin.getLngLat();
          setPin(p.lng, p.lat, false);
        });
      } else if (!(pin.getLngLat().lng === center[0] && pin.getLngLat().lat === center[1])) pin.setLngLat(center);
      const e = eastOf(center, r);
      if (!handle) {
        const el = document.createElement('div');
        el.className = 'sched-handle';
        el.title = 'Drag to size the geofence';
        handle = new ml.Marker({ element: el, draggable: true }).setLngLat(e).addTo(map);
        handle.on('drag', () => {
          const h = handle.getLngLat();
          radius = clampRadius(distanceM(center, [h.lng, h.lat]));
        });
        handle.on('dragend', () => handle.setLngLat(eastOf(center, clampRadius(Number(radius)))));
      } else handle.setLngLat(e);
    } else {
      pin?.remove();
      handle?.remove();
      pin = handle = null;
    }
  }

  $effect(() => {
    // Typed coordinates and a typed radius move the pin and the ring too.
    center;
    r;
    sync();
  });

  function fit() {
    if (!map || !center) return;
    const f = circle(center, Math.max(r, 60));
    const xs = f.geometry.coordinates[0].map((p) => p[0]);
    const ys = f.geometry.coordinates[0].map((p) => p[1]);
    map.fitBounds([[Math.min(...xs), Math.min(...ys)], [Math.max(...xs), Math.max(...ys)]], { padding: 48, maxZoom: 18, duration: 600 });
  }

  async function getJSON(url: string) {
    const res = await fetch(url, { headers: { Accept: 'application/json' }, credentials: 'same-origin' });
    if (!res.ok) throw new Error(String(res.status));
    return res.json();
  }

  async function setPin(lo: number, la: number, fromSearch: boolean) {
    lng = fixed(lo);
    lat = fixed(la);
    if (fromSearch) fit();
    try {
      const z = await getJSON(`/geo/timezone?lat=${la}&lng=${lo}`);
      if (z.timezone && !tzManual) timezone = z.timezone;
    } catch {}
    if (!fromSearch && (!address || addressAuto)) {
      try {
        const a = await getJSON(`/geo/reverse?lat=${la}&lng=${lo}`);
        if (a.results?.[0]?.label) {
          address = a.results[0].label;
          addressAuto = true;
        }
      } catch {}
    }
  }

  function onSearchInput() {
    clearTimeout(timer);
    searchNote = '';
    if (q.trim().length < 3) {
      results = [];
      return;
    }
    timer = setTimeout(async () => {
      searching = true;
      try {
        const bias = center ? `&lat=${center[1]}&lng=${center[0]}` : '';
        const j = await getJSON(`/geo/search?q=${encodeURIComponent(q.trim())}${bias}`);
        results = j.results ?? [];
        if (!results.length) searchNote = 'No match. Try the street and city, or click the map to drop the pin.';
      } catch {
        results = [];
        searchNote = 'Address search is not available right now. Click the map to drop the pin, or type the coordinates.';
      }
      searching = false;
    }, 250);
  }

  function choose(x: any) {
    address = x.label;
    addressAuto = true;
    q = x.label;
    results = [];
    setPin(x.lng, x.lat, true);
  }

  onMount(() => {
    let gone = false;
    (async () => {
      try {
        const st = await getJSON('/geo/status');
        if (!st.basemap) throw new Error('no basemap');
        const [mod, bm, worker] = await Promise.all([
          import('maplibre-gl'),
          import('@protomaps/basemaps'),
          import('maplibre-gl/dist/maplibre-gl-worker.mjs?worker&url'),
          import('maplibre-gl/dist/maplibre-gl.css'),
        ]);
        if (gone) return;
        ml = mod.default ?? mod;
        // The tile worker is bundled with the page, so the map needs no file from anywhere else.
        ml.setWorkerUrl(worker.default);
        const origin = location.origin;
        const layers = bm.layers('protomaps', bm.namedFlavor('light'), { lang: 'en' }).filter((l: any) => !JSON.stringify(l.layout ?? {}).includes('icon-image'));
        map = new ml.Map({
          container: mapEl,
          style: {
            version: 8,
            glyphs: origin + '/geo/glyphs/{fontstack}/{range}.pbf',
            sources: {
              protomaps: { type: 'vector', tiles: [origin + '/geo/tiles/{z}/{x}/{y}.mvt'], minzoom: 0, maxzoom: 15, attribution: '© <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noreferrer">OpenStreetMap</a> contributors' },
            },
            layers,
          },
          center: center ?? [-98.5, 39.8],
          zoom: center ? 16 : 3.5,
          attributionControl: { compact: false },
        });
        map.addControl(new ml.NavigationControl({ showCompass: false }), 'top-right');
        map.on('load', () => {
          map.addSource('fence', { type: 'geojson', data: fenceGeoJSON() });
          map.addLayer({ id: 'fence-fill', type: 'fill', source: 'fence', paint: { 'fill-color': '#0e7490', 'fill-opacity': 0.16 } });
          map.addLayer({ id: 'fence-line', type: 'line', source: 'fence', paint: { 'line-color': '#0e7490', 'line-width': 2 } });
          state = 'ready';
          sync();
          if (center) fit();
        });
        map.on('click', (e: any) => setPin(e.lngLat.lng, e.lngLat.lat, false));
        map.on('error', () => {});
      } catch {
        if (!gone) state = 'off';
      }
    })();
    return () => {
      gone = true;
    };
  });

  onDestroy(() => {
    clearTimeout(timer);
    map?.remove?.();
  });
</script>

<div class="sched-picker">
  <div class="sched-search">
    <label>Find the address
      <input type="search" bind:value={q} oninput={onSearchInput} autocomplete="off" placeholder="Start typing a street, city or place" />
    </label>
    {#if results.length}
      <ul id="sched-results" class="sched-results" aria-label="Address matches">
        {#each results as x}
          <li><button type="button" class="ghost small" onclick={() => choose(x)}>{x.label}</button></li>
        {/each}
      </ul>
    {/if}
    {#if searching}<p class="muted small" aria-live="polite">Searching</p>{/if}
    {#if searchNote}<p class="muted small" role="status">{searchNote}</p>{/if}
  </div>

  <div class="sched-map-wrap" hidden={state === 'off'}>
    <div class="sched-map" bind:this={mapEl} role="region" aria-label={'Map with the pin and geofence' + (name ? ' of ' + name : '')}></div>
    <p class="muted small">Click the map or drag the red pin to place the location. Drag the round handle on the circle to size the geofence.</p>
  </div>
  {#if state !== 'ready'}
    <svg class="sched-fence" viewBox="0 0 120 120" role="img" aria-label={'Geofence of ' + r + ' meters' + (name ? ' around ' + name : '')}>
      <circle cx="60" cy="60" r="52" class="ring" />
      <circle cx="60" cy="60" r="3" class="pin" />
      <text x="60" y="114" text-anchor="middle">{r} m</text>
    </svg>
  {/if}
  {#if state === 'off'}<p class="muted small" role="status">The map is not available right now. Type the address and the coordinates below instead.</p>{/if}

  <label>Address
    <input name="location" bind:value={address} oninput={() => (addressAuto = false)} placeholder="Street, city, state" aria-invalid={errors.location ? 'true' : undefined} />
  </label>
  <div class="row">
    <label>Latitude <input name="lat" inputmode="decimal" bind:value={lat} aria-invalid={errors.lat ? 'true' : undefined} aria-describedby={errors.lat ? 'err-lat' : undefined} /></label>
    <label>Longitude <input name="lng" inputmode="decimal" bind:value={lng} aria-invalid={errors.lat ? 'true' : undefined} /></label>
  </div>
  {#if errors.lat}<p class="sched-error" id="err-lat" role="alert">{errors.lat}</p>{/if}
  <div class="row">
    <label>Geofence radius, meters ({MIN_RADIUS} to {MAX_RADIUS})
      <input type="number" name="radius_m" min={MIN_RADIUS} max={MAX_RADIUS} step="5" bind:value={radius} aria-invalid={errors.radius_m ? 'true' : undefined} aria-describedby={errors.radius_m ? 'err-radius' : undefined} />
    </label>
    <label>Drag to size
      <input type="range" min={MIN_RADIUS} max={MAX_RADIUS} step="5" value={r} oninput={(e) => (radius = Number(e.currentTarget.value))} aria-label="Geofence radius" />
    </label>
  </div>
  {#if errors.radius_m}<p class="sched-error" id="err-radius" role="alert">{errors.radius_m}</p>{/if}
  <label>Time zone
    <select name="timezone" bind:value={timezone} onchange={() => (tzManual = true)} aria-invalid={errors.timezone ? 'true' : undefined} aria-describedby={errors.timezone ? 'err-tz' : undefined}>
      <option value="">Choose a time zone</option>
      {#each zoneList as z}<option value={z}>{z}</option>{/each}
    </select>
  </label>
  {#if errors.timezone}<p class="sched-error" id="err-tz" role="alert">{errors.timezone}</p>{/if}
</div>
