<script lang="ts">
  // @ts-nocheck
  // The PDF viewer in Files: pages, zoom, fit to width, thumbnails, text search and select, rotation, print and download. pdf.js (Apache-2.0)
  // is bundled with Hearth and loaded only when a PDF is opened; the bytes come from the permission-checked attachment route.
  import { onMount, onDestroy, tick } from 'svelte';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const doc = $derived(pg.Doc);
  const att = $derived((pg.Attachments ?? [])[0]);
  const src = $derived(att ? `/documents/${doc.ID}/files/${att.FileID}` : '');

  let host: HTMLDivElement;
  let viewerEl: HTMLDivElement;
  let state = $state<'loading' | 'ready' | 'error'>('loading');
  let progress = $state(0);
  let problem = $state('');
  let pages = $state(0);
  let page = $state(1);
  let pageInput = $state('1');
  let scale = $state(1);
  let fit = $state(true);
  let rotation = $state(0);
  let thumbs = $state(typeof window !== 'undefined' && window.innerWidth > 800);
  let query = $state('');
  let found = $state<{ current: number; total: number } | null>(null);
  let printing = $state(false);
  let pdf: any = null;
  let pdfViewer: any = null;
  let bus: any = null;
  let lib: any = null;
  let task: any = null;
  let thumbObserver: IntersectionObserver | null = null;
  let sheet: HTMLLinkElement | null = null;
  const thumbDone = new Set<number>();

  onMount(async () => {
    try {
      // pdf_viewer.mjs reads the core library from globalThis.pdfjsLib, so the core is loaded and published first.
      const core = await import('pdfjs-dist/build/pdf.mjs');
      (globalThis as any).pdfjsLib = core;
      const [web, workerUrl] = await Promise.all([
        import('pdfjs-dist/web/pdf_viewer.mjs'),
        import('pdfjs-dist/build/pdf.worker.min.mjs?url').then((m) => m.default),
      ]);
      // The viewer's stylesheet is global, so it is attached while this page is open and taken off when it closes. Left on, it would restyle
      // every page opened afterwards.
      sheet = document.createElement('link');
      sheet.rel = 'stylesheet';
      sheet.href = '/pdfjs/pdf_viewer.css';
      await new Promise<void>((done) => { sheet.onload = () => done(); sheet.onerror = () => done(); document.head.appendChild(sheet); });
      lib = core;
      core.GlobalWorkerOptions.workerSrc = workerUrl;
      host.addEventListener('wheel', onWheel, { passive: false });
      host.addEventListener('gesturestart', onGestureStart as EventListener, { passive: false });
      host.addEventListener('gesturechange', onGestureChange as EventListener, { passive: false });
      host.addEventListener('gestureend', onGestureEnd as EventListener, { passive: false });
      bus = new web.EventBus();
      const linkService = new web.PDFLinkService({ eventBus: bus });
      const findController = new web.PDFFindController({ eventBus: bus, linkService });
      pdfViewer = new web.PDFViewer({ container: host, viewer: viewerEl, eventBus: bus, linkService, findController, textLayerMode: 1 });
      linkService.setViewer(pdfViewer);
      bus.on('pagesinit', async () => {
        pdfViewer.currentScaleValue = 'page-width';
        pages = pdf.numPages;
        scale = pdfViewer.currentScale;
        state = 'ready';
        await tick();
        queueThumbs();
      });
      bus.on('pagechanging', (e: any) => { page = e.pageNumber; pageInput = String(e.pageNumber); });
      bus.on('scalechanging', (e: any) => { scale = e.scale; });
      bus.on('updatefindmatchescount', (e: any) => { found = e.matchesCount; });
      bus.on('updatefindcontrolstate', (e: any) => { found = e.matchesCount; });
      task = core.getDocument({ url: src, withCredentials: true, wasmUrl: '/pdfjs/wasm/', cMapUrl: '/pdfjs/cmaps/', cMapPacked: true, standardFontDataUrl: '/pdfjs/standard_fonts/' });
      task.onProgress = (p: any) => { if (p.total) progress = Math.min(99, Math.round((p.loaded / p.total) * 100)); };
      pdf = await task.promise;
      pdfViewer.setDocument(pdf);
      linkService.setDocument(pdf, null);
    } catch (e: any) {
      console.error('pdf viewer', e?.name, e?.message);
      state = 'error';
      problem = e?.name === 'PasswordException' ? 'This PDF is protected by a password.' : 'This PDF could not be opened.';
    }
  });
  onDestroy(() => { if (typeof document === 'undefined') return; sheet?.remove(); thumbObserver?.disconnect(); task?.destroy?.(); pdf?.destroy?.(); document.body.classList.remove('pdf-printing'); document.querySelector('.pdf-printarea')?.remove(); });

  function go(n: number) { if (pdfViewer && n >= 1 && n <= pages) pdfViewer.currentPageNumber = n; }
  function jump(e: Event) { e.preventDefault(); const n = parseInt(pageInput, 10); if (Number.isFinite(n)) go(Math.min(Math.max(n, 1), pages)); pageInput = String(page); }
  function zoom(by: number) { fit = false; pdfViewer.currentScale = Math.min(5, Math.max(0.25, +(pdfViewer.currentScale * by).toFixed(3))); }
  // Ctrl+wheel and a trackpad pinch zoom the pages, not the browser's page, and the point under the pointer stays under it.
  // A wheel notch moves one zoom button step; a pinch sends many small deltas and zooms smoothly.
  function onWheel(e: WheelEvent) {
    if (!(e.ctrlKey || e.metaKey) || !pdfViewer || state !== 'ready') return;
    e.preventDefault();
    const cur = pdfViewer.currentScale;
    const notch = e.deltaMode !== 0 || Math.abs(e.deltaY) >= 50;
    const want = notch ? (e.deltaY < 0 ? cur * 1.2 : cur / 1.2) : cur * Math.exp(-e.deltaY * 0.01);
    const next = Math.min(5, Math.max(0.25, want));
    if (Math.abs(next - cur) < 0.005) return;
    fit = false;
    pdfViewer.updateScale({ scaleFactor: next / cur, origin: [e.clientX, e.clientY] });
  }
  // Safari reports a trackpad pinch as gesture events, with a scale that runs from 1 at the start of the pinch, and gives no wheel events.
  let gestureBase = 1;
  function onGestureStart(e: Event) { e.preventDefault(); gestureBase = pdfViewer ? pdfViewer.currentScale : 1; }
  function onGestureChange(e: Event) {
    e.preventDefault();
    if (!pdfViewer || state !== 'ready') return;
    const g = e as unknown as { scale: number; clientX: number; clientY: number };
    const cur = pdfViewer.currentScale;
    const next = Math.min(5, Math.max(0.25, gestureBase * g.scale));
    if (Math.abs(next - cur) < 0.005) return;
    fit = false;
    pdfViewer.updateScale({ scaleFactor: next / cur, origin: [g.clientX, g.clientY] });
  }
  function onGestureEnd(e: Event) { e.preventDefault(); }
  function fitWidth() { fit = true; pdfViewer.currentScaleValue = 'page-width'; }
  function fitPage() { fit = false; pdfViewer.currentScaleValue = 'page-fit'; }
  function rotate() { rotation = (rotation + 90) % 360; pdfViewer.pagesRotation = rotation; thumbDone.clear(); queueThumbs(); }
  function find(again = true, back = false) {
    if (!bus) return;
    bus.dispatch('find', { source: host, type: again ? 'again' : '', query, caseSensitive: false, entireWord: false, highlightAll: true, findPrevious: back, matchDiacritics: false });
  }
  function onSearchKey(e: KeyboardEvent) { if (e.key === 'Enter') { e.preventDefault(); find(true, e.shiftKey); } if (e.key === 'Escape') { query = ''; find(false); found = null; } }
  function onKey(e: KeyboardEvent) {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'f') { e.preventDefault(); (document.getElementById('pdf-find') as HTMLInputElement)?.focus(); }
  }

  // Thumbnails are drawn small, and only once they scroll into view.
  function queueThumbs() {
    thumbObserver?.disconnect();
    thumbObserver = new IntersectionObserver((entries) => {
      for (const en of entries) if (en.isIntersecting) { const n = +(en.target as HTMLElement).dataset.n; drawThumb(n, en.target.querySelector('canvas')); }
    }, { root: document.querySelector('.pdf-thumbs'), rootMargin: '200px' });
    document.querySelectorAll('.pdf-thumb').forEach((el) => thumbObserver!.observe(el));
  }
  async function drawThumb(n: number, canvas: HTMLCanvasElement | null) {
    if (!pdf || !canvas || thumbDone.has(n)) return;
    thumbDone.add(n);
    const p = await pdf.getPage(n);
    const vp0 = p.getViewport({ scale: 1, rotation: (p.rotate + rotation) % 360 });
    const vp = p.getViewport({ scale: 110 / vp0.width, rotation: (p.rotate + rotation) % 360 });
    const ratio = window.devicePixelRatio || 1;
    canvas.width = Math.floor(vp.width * ratio); canvas.height = Math.floor(vp.height * ratio);
    canvas.style.width = `${Math.floor(vp.width)}px`; canvas.style.height = `${Math.floor(vp.height)}px`;
    await p.render({ canvasContext: canvas.getContext('2d'), viewport: vp, transform: ratio !== 1 ? [ratio, 0, 0, ratio, 0, 0] : null }).promise;
  }

  // Print draws every page into a print-only area of this page, so nothing is sent anywhere and no frame is needed.
  async function print() {
    if (!pdf || printing) return;
    printing = true;
    const area = document.createElement('div');
    area.className = 'pdf-printarea';
    document.body.appendChild(area);
    try {
      for (let n = 1; n <= pdf.numPages; n++) {
        const p = await pdf.getPage(n);
        const vp = p.getViewport({ scale: 150 / 72, rotation: (p.rotate + rotation) % 360 });
        const c = document.createElement('canvas');
        c.width = Math.floor(vp.width); c.height = Math.floor(vp.height);
        await p.render({ canvasContext: c.getContext('2d'), viewport: vp, intent: 'print' }).promise;
        c.style.width = '100%'; c.style.pageBreakAfter = 'always';
        area.appendChild(c);
      }
      document.body.classList.add('pdf-printing');
      window.print();
    } finally {
      document.body.classList.remove('pdf-printing');
      area.remove();
      printing = false;
    }
  }
</script>

<svelte:window onkeydown={onKey} />

<section class="pdfapp" data-pdf-viewer data-state={state}>
  <div class="pdfbar" role="toolbar" aria-label="PDF tools">
    <button type="button" class="ghost small" aria-pressed={thumbs} aria-label="Pages" title="Show or hide the page thumbnails" onclick={() => { thumbs = !thumbs; queueMicrotask(() => { if (thumbs) queueThumbs(); pdfViewer && (fit ? fitWidth() : null); }); }}>Pages</button>
    <span class="pdftitle" title={doc?.Title}>{doc?.Title}</span>
    <span class="grow"></span>
    <form class="pdfpage" onsubmit={jump}>
      <button type="button" class="ghost small" aria-label="Previous page" disabled={state !== 'ready' || page <= 1} onclick={() => go(page - 1)}>&lsaquo;</button>
      <input aria-label="Page number" inputmode="numeric" size="3" bind:value={pageInput} disabled={state !== 'ready'}>
      <span class="muted small">of {pages || '-'}</span>
      <button type="button" class="ghost small" aria-label="Next page" disabled={state !== 'ready' || page >= pages} onclick={() => go(page + 1)}>&rsaquo;</button>
    </form>
    <span class="pdfzoom">
      <button type="button" class="ghost small" aria-label="Zoom out" disabled={state !== 'ready'} onclick={() => zoom(1 / 1.2)}>&minus;</button>
      <span class="muted small pdfpct" aria-live="polite">{Math.round(scale * 100)}%</span>
      <button type="button" class="ghost small" aria-label="Zoom in" disabled={state !== 'ready'} onclick={() => zoom(1.2)}>+</button>
      <button type="button" class="ghost small" aria-pressed={fit} disabled={state !== 'ready'} onclick={fitWidth}>Fit width</button>
      <button type="button" class="ghost small" disabled={state !== 'ready'} onclick={fitPage}>Fit page</button>
    </span>
    <button type="button" class="ghost small" aria-label="Rotate clockwise" disabled={state !== 'ready'} onclick={rotate}>Rotate</button>
    <span class="pdffind">
      <input id="pdf-find" type="search" placeholder="Find in PDF" aria-label="Find in PDF" bind:value={query} onkeydown={onSearchKey} oninput={() => find(false)} disabled={state !== 'ready'}>
      {#if found && query}<span class="muted small" aria-live="polite">{found.total ? `${found.current} of ${found.total}` : 'No matches'}</span>
        <button type="button" class="ghost small" aria-label="Previous match" onclick={() => find(true, true)}>&uarr;</button>
        <button type="button" class="ghost small" aria-label="Next match" onclick={() => find(true)}>&darr;</button>{/if}
    </span>
    <button type="button" class="ghost small" disabled={state !== 'ready' || printing} onclick={print}>{printing ? 'Preparing' : 'Print'}</button>
    <a class="small" href={src} download={att?.Filename} data-pdf-download>Download</a>
  </div>

  <div class="pdfbody">
    {#if thumbs}
      <nav class="pdf-thumbs" aria-label="Page thumbnails" data-pdf-thumbs>
        {#each Array(pages) as _, i}
          <button type="button" class="pdf-thumb" class:on={page === i + 1} data-n={i + 1} aria-label={`Page ${i + 1}`} aria-current={page === i + 1 ? 'page' : undefined} onclick={() => go(i + 1)}>
            <canvas></canvas><span class="muted small">{i + 1}</span>
          </button>
        {/each}
      </nav>
    {/if}
    <div class="pdfstage">
      {#if state === 'loading'}
        <div class="pdfstatus" role="status" data-pdf-loading><span class="spin" aria-hidden="true"></span> Opening the PDF{progress ? ` ${progress}%` : ''}</div>
      {:else if state === 'error'}
        <div class="pdfstatus" role="alert" data-pdf-error>{problem} <a href={src}>Download it</a> to open it elsewhere.</div>
      {/if}
      <div class="pdfscroll" bind:this={host} class:veiled={state !== 'ready'}><div class="pdfViewer" bind:this={viewerEl}></div></div>
    </div>
  </div>
</section>

<style>
  .pdfapp { max-width: 100%; overflow: hidden; display: flex; flex-direction: column; height: calc(100dvh - 7.5rem); min-height: 22rem; border: 1px solid var(--line); background: var(--panel, transparent); }
  .pdfbar { display: flex; flex-wrap: wrap; align-items: center; gap: var(--s-1) var(--s-3); padding: var(--s-1) var(--s-2); border-bottom: 1px solid var(--line); }
  .pdfbar :global(button), .pdfbar input { border-radius: 4px; }
  .pdftitle { font-weight: 600; min-width: 0; max-width: 18rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .grow { flex: 1 1 0; }
  .pdfpage, .pdfzoom, .pdffind { display: inline-flex; flex-wrap: wrap; align-items: center; gap: var(--s-1); max-width: 100%; min-width: 0; }
  .pdfpage input { width: 3rem; text-align: center; }
  .pdfpct { min-width: 2.6rem; text-align: center; font-variant-numeric: tabular-nums; }
  .pdffind input { width: 11rem; }
  .pdfbody { flex: 1 1 0; display: flex; min-height: 0; }
  .pdf-thumbs { flex: none; width: 8.5rem; overflow-y: auto; border-right: 1px solid var(--line); padding: var(--s-2); display: flex; flex-direction: column; gap: var(--s-2); align-items: center; }
  .pdf-thumb { all: unset; box-sizing: border-box; cursor: pointer; display: flex; flex-direction: column; align-items: center; gap: 2px; padding: 4px; border: 2px solid transparent; min-height: 6rem; }
  .pdf-thumb.on { border-color: var(--accent); }
  .pdf-thumb:focus-visible { outline: 2px solid var(--accent); }
  .pdf-thumb canvas { background: #fff; box-shadow: 0 0 0 1px var(--line); min-width: 110px; min-height: 140px; }
  .pdfstage { position: relative; flex: 1 1 0; min-width: 0; }
  .pdfscroll { position: absolute; inset: 0; overflow: auto; background: var(--bg-deep, rgba(127, 127, 127, 0.12)); }
  .pdfscroll.veiled { visibility: hidden; }
  .pdfstatus { position: absolute; inset: 0; z-index: 2; background: var(--panel, var(--bg)); display: flex; align-items: center; justify-content: center; gap: var(--s-2); color: var(--muted); padding: var(--s-4); text-align: center; }
  .spin { width: 1rem; height: 1rem; border: 2px solid var(--line); border-top-color: var(--accent); border-radius: 50%; animation: pdfspin 0.8s linear infinite; }
  @keyframes pdfspin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) { .spin { animation: none; } }
  @media (max-width: 800px) {
    .pdfapp { height: calc(100dvh - 6rem); }
    .pdftitle { display: none; }
    .pdf-thumbs { position: absolute; z-index: 3; top: 0; bottom: 0; left: 0; background: var(--panel, var(--bg)); width: 7.5rem; }
    .pdfbody { position: relative; }
    .pdffind input { width: 8rem; }
  }
  :global(.pdf-printarea) { display: none; }
  @media print {
    :global(body.pdf-printing > *:not(.pdf-printarea)) { display: none !important; }
    :global(body.pdf-printing > .pdf-printarea) { display: block !important; }
  }
  /* pdf.js draws pages on white; the page frame follows the palette, the pages stay paper. */
  .pdfscroll :global(.page) { margin: var(--s-2) auto; box-shadow: 0 0 0 1px var(--line); }
  .pdfscroll :global(.textLayer ::selection) { background: rgba(80, 140, 255, 0.35); }
</style>
