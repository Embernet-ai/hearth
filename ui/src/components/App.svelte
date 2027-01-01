<script lang="ts">
  import Loader from './Loader.svelte';
  import type { Envelope } from '../lib/types';
  import { getPage, loadPage, post, PageError } from '../lib/api';
  import { router, intercept } from '../lib/router.svelte';
  import Shell from './Shell.svelte';
  import Login from '../views/Login.svelte';
  import Anonymous from './Anonymous.svelte';
  import { loadAssets } from '../lib/assets';
  import { tick } from 'svelte';
  import { bindInteractions, installInteractions } from '../lib/interact';
  import { remember, recall, forgetAll, staleRetryMs } from '../lib/pagecache';
  import { installChatAlerts } from '../lib/chatalerts';
  import { REFRESH_GAP_MS } from '../lib/pagecache';
  import { setZone, deviceZone } from '../lib/userzone';

  let env = $state<Envelope | null>(null);
  // Changes whenever a different page, or the answer to a form, arrives, so a view is drawn fresh. A refresh in place does not
  // change it: the view stays, and the data under it moves.
  let epoch = $state(0);
  let failure = $state<string | null>(null);
  let loading = $state(true);

  // Load the data for whatever the address bar says, and again whenever it changes.
  //
  // A page the person has already seen (the dashboard, which reads a dozen services) is drawn at once from what was
  // last read, and the fresh read replaces it in place when it arrives. Without that, going back to the dashboard
  // left the page you came from on the screen for as long as the server took, which read as a click that did nothing.
  $effect(() => {
    const want = router.current;
    const ctl = new AbortController();
    let retry: ReturnType<typeof setTimeout> | undefined;
    const seen = recall(want);
    if (seen) {
      env = seen;
      epoch++;
      loadAssets(seen.assets);
      loading = false;
    } else {
      loading = true;
    }
    failure = null;
    const read = (tries: number) => {
      loadPage(want, ctl.signal)
        .then(({ env: e, url }) => {
          if (ctl.signal.aborted) return;
          const inPlace = !!seen && e.template === env?.template;
          env = e;
          if (!inPlace) epoch++;
          remember(want, e);
          loadAssets(e.assets);
          // A signed-out request is redirected by the server; show the address it ended at.
          if (url !== want) router.go(url, true);
          askedFor = '';
          // The server sent what it had last read while it reads again: ask once more in a moment.
          const wait = staleRetryMs(e, tries);
          if (wait) retry = setTimeout(() => read(tries + 1), wait);
        })
        .catch((err) => {
          if (ctl.signal.aborted) return;
          // The real cause goes to the console, so a screen that says only "could not be reached" can be traced.
          console.error('hearth: page load failed', want, err);
          // A page already on the screen stays; the failure to refresh it is not shown over it.
          if (seen) return;
          // The page could not be had as data. With no signal the service worker answers with the page it last saved (HTML) or its
          // no-signal page; the server's own answer is what knows how to show those, so go there rather than leave a dead end.
          // Once: a second failure for the same address is shown, not retried forever.
          if (((err instanceof PageError && /not page data/.test(err.message)) || (err instanceof TypeError && navigator.onLine)) && askedFor !== want) { askedFor = want; try { sessionStorage.setItem('hearth.asked', want); } catch { /* nothing remembered */ } location.replace(want); return; }
          failure = err instanceof PageError ? err.message : 'Hearth could not be reached. Check the connection and try again.';
        })
        .finally(() => {
          if (!ctl.signal.aborted) loading = false;
        });
    };
    read(0);
    return () => {
      ctl.abort();
      clearTimeout(retry);
    };
  });

  $effect(() => {
    if (env) document.title = env.page.Title ? `${env.page.Title} · Hearth` : 'Hearth';
  });

  // The person's own time zone: every time the browser formats is read in the zone the page names. The first time somebody is here with
  // no zone of their own, this device says which one it is set to, once; a zone they picked is never replaced by it.
  let reportedZone = false;
  $effect(() => {
    const p = env?.page as { Zone?: string; ZoneSource?: string; Identity?: unknown } | undefined;
    setZone(p?.Zone);
    if (p?.Identity && !p.ZoneSource && !reportedZone) {
      const z = deviceZone();
      if (z) {
        reportedZone = true;
        void fetch('/settings/timezone', { method: 'POST', headers: { 'Content-Type': 'application/json', Accept: 'application/json' }, credentials: 'same-origin', body: JSON.stringify({ zone: z, source: 'device' }) })
          .then((r) => { if (r.ok) window.dispatchEvent(new Event('hearth:refresh')); })
          .catch(() => { reportedZone = false; });
      }
    }
  });

  // The address the browser was last sent to for a page that would not come as data.
  let askedFor = '';
  try { askedFor = sessionStorage.getItem('hearth.asked') ?? ''; } catch { /* nothing remembered */ }
  $effect(() => {
    try { sessionStorage.setItem('hearth.asked', askedFor); } catch { /* nothing remembered */ }
  });

  function setEnv(e: Envelope, url: string) {
    // A kept page is shown at once and the fresh read replaces it in place, so saving something does not empty it (that made the
    // first return to the dashboard after opening a chat wait for the whole read). Signing in or out is a different person.
    if (e.template === 'login' || !e.page.Identity) forgetAll();
    env = e;
    epoch++;
    loadAssets(e.assets);
    router.go(url, true);
  }

  bindInteractions(setEnv);
  installInteractions();

  // The server says something changed (live.js), or a field saved itself: fetch this page's data again and update in place.
  // A refresh never runs more than once in REFRESH_GAP_MS and never while the tab is hidden (coming back to it refreshes, see live.js), so
  // nothing that asks again and again can turn into a stream of page reads: a page read costs the server about half a second.
  let refreshing: number | undefined;
  let lastRefresh = 0;
  function refresh(ev?: Event) {
    window.clearTimeout(refreshing);
    const now = (ev as CustomEvent | undefined)?.detail?.now;
    const wait = Math.max(now ? 0 : 250, lastRefresh + REFRESH_GAP_MS - Date.now());
    refreshing = window.setTimeout(async () => {
      if (document.visibilityState === 'hidden') return;
      lastRefresh = Date.now();
      const want = router.current;
      try {
        const { env: e } = await getPage(want);
        if (router.current === want && e.template === env?.template) {
          remember(want, e);
          window.dispatchEvent(new Event('hearth:refresh-start'));
          env = e;
          await tick();
          window.dispatchEvent(new Event('hearth:refresh-end'));
        }
      } catch {
        /* the next change tries again */
      }
    }, wait);
  }

  $effect(() => installChatAlerts());

  $effect(() => {
    window.addEventListener('hearth:refresh', refresh);
    return () => window.removeEventListener('hearth:refresh', refresh);
  });

  async function signOut() {
    const r = await post('/logout', new FormData());
    setEnv(r.env, r.url);
  }
</script>

<svelte:window onclick={intercept} />

{#if failure}
  <main class="centered-page"><section class="card"><h1>Hearth</h1><p class="err">{failure}</p><button type="button" onclick={() => router.go(router.current, true)}>Try again</button></section></main>
{:else if env}
  {#if env.template === 'login'}
    <Login {env} onEnv={setEnv} />
  {:else if !env.page.Identity}
    <!-- A page somebody sees before they are signed in (first-run setup, choosing a password from a link): no rail, no top bar. -->
    <main class="centered-page">{#key epoch}<Anonymous {env} {setEnv} {epoch} />{/key}</main>
  {:else}
    <Shell {env} {epoch} onEnv={setEnv} onSignOut={signOut} />
  {/if}
{:else if loading}
  <main class="centered-page"><Loader /></main>
{/if}
