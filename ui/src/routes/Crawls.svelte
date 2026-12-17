<script>
  import { onDestroy, tick } from 'svelte';
  import { getJSON, postJSON } from '../lib/api.js';
  import { config } from '../lib/config.svelte.js';
  import { formatDate, formatTime, duration, daysAgo, monthsAgo, human } from '../lib/format.js';

  // Start form
  let since = $state(daysAgo(7));
  let until = $state('');
  let limit = $state('');
  let testimony = $state(true);
  let files = $state(false);
  let refresh = $state(false);
  let adapter = $state(''); // '' = every source
  let sources = $state([]); // [{id, name}] from GET /api/crawls
  let starting = $state(false);
  let formError = $state('');

  // Date presets fill "Meetings from" and clear "Meetings to". They are worked
  // out when clicked, so a page left open overnight still picks today's range.
  const presets = [
    { label: 'Last week', from: () => daysAgo(7) },
    { label: 'Last month', from: () => monthsAgo(1) },
    { label: 'Last 3 months', from: () => monthsAgo(3) },
    { label: 'Last year', from: () => monthsAgo(12) },
    { label: 'Last 2 years', from: () => monthsAgo(24) },
    { label: 'Since 2021', from: () => '2021-01-01', note: 'A full backfill takes hours.' },
  ];
  function applyPreset(p) {
    since = p.from();
    until = '';
  }
  let activePreset = $derived(until === '' ? presets.find((p) => p.from() === since) : undefined);

  // Runs
  let runs = $state([]);
  let active = $state(null);
  let log = $state([]);
  let loadError = $state('');
  let expanded = $state(null);
  let cancelling = $state(false);
  let now = $state(Date.now());

  let source = null;
  let logEl = $state();
  const MAX_LOG = 300;

  async function refreshList() {
    try {
      const res = await getJSON('/api/crawls');
      runs = res.runs;
      sources = res.sources ?? [];
      loadError = '';
      if (res.active && (!active || active.id !== res.active.id)) {
        watch(res.active);
      } else if (!res.active && active && !source) {
        active = null;
      }
    } catch (e) {
      loadError = e.message;
    }
  }

  function watch(run) {
    source?.close();
    active = run;
    log = [];
    cancelling = false;
    source = new EventSource(`/api/crawls/${run.id}/events`);
    source.addEventListener('page', async (msg) => {
      const e = JSON.parse(msg.data);
      if (!active) return;
      active.counts = e.counts;
      active.queued = e.queued;
      const row = runs.find((r) => r.id === active.id);
      if (row) row.counts = e.counts;
      log.push(e);
      if (log.length > MAX_LOG) log.splice(0, log.length - MAX_LOG);
      const stick = logEl && logEl.scrollHeight - logEl.scrollTop - logEl.clientHeight < 40;
      await tick();
      if (stick && logEl) logEl.scrollTop = logEl.scrollHeight;
    });
    source.addEventListener('done', () => {
      source?.close();
      source = null;
      const id = active?.id;
      active = null;
      refreshList().then(() => (expanded = id));
    });
    source.onerror = () => {
      // The browser retries on its own; if the run has ended, the list refresh picks that up.
      if (source?.readyState === EventSource.CLOSED) {
        source = null;
        refreshList();
      }
    };
  }

  async function start(e) {
    e.preventDefault();
    formError = '';
    starting = true;
    try {
      const run = await postJSON('/api/crawls', {
        since,
        until,
        limit: limit === '' ? 0 : Number(limit),
        testimony,
        files,
        refresh,
        adapter,
      });
      watch({ ...run, counts: run.counts, queued: 0 });
      refreshList();
    } catch (err) {
      formError = err.message;
    } finally {
      starting = false;
    }
  }

  async function cancel() {
    if (!active) return;
    cancelling = true;
    try {
      await postJSON(`/api/crawls/${active.id}/cancel`);
    } catch (err) {
      cancelling = false;
      formError = err.message;
    }
  }

  refreshList();
  const poll = setInterval(() => {
    if (!active) refreshList(); // picks up crawls started from the command line
  }, 10000);
  const clock = setInterval(() => (now = Date.now()), 1000);
  onDestroy(() => {
    clearInterval(poll);
    clearInterval(clock);
    source?.close();
  });

  const statusTone = {
    running: 'bg-sky-100 text-sky-800 ring-sky-600/20 dark:bg-sky-500/10 dark:text-sky-300',
    succeeded: 'bg-emerald-100 text-emerald-800 ring-emerald-600/20 dark:bg-emerald-500/10 dark:text-emerald-300',
    with_errors: 'bg-orange-100 text-orange-800 ring-orange-600/30 dark:bg-orange-500/10 dark:text-orange-300',
    failed: 'bg-rose-100 text-rose-800 ring-rose-600/20 dark:bg-rose-500/10 dark:text-rose-300',
    cancelled: 'bg-amber-100 text-amber-800 ring-amber-600/20 dark:bg-amber-500/10 dark:text-amber-300',
    interrupted: 'bg-amber-100 text-amber-800 ring-amber-600/20 dark:bg-amber-500/10 dark:text-amber-300',
  };

  function window_(r) {
    return r.until ? `${formatDate(r.since)} to ${formatDate(r.until)}` : `Since ${formatDate(r.since)}`;
  }
  function shortUrl(u) {
    try {
      const x = new URL(u);
      return decodeURIComponent(x.pathname.replace(/^\/council\/documents\//, '')) + x.search;
    } catch {
      return u;
    }
  }
  const sourceName = (id) => sources.find((x) => x.id === id)?.name ?? id;
  function options(r) {
    const o = [];
    if (sources.length > 1) o.push(r.adapter ? sourceName(r.adapter) : 'every source');
    if (r.limit) o.push(`limit ${r.limit}`);
    if (!r.testimony) o.push('no testimony');
    if (r.files) o.push('with files');
    if (r.refresh) o.push('refresh');
    return o.join(', ');
  }

  let elapsed = $derived(active ? (now, duration(active.startedAt)) : '');
</script>

<div>
  <h1 class="text-2xl font-semibold tracking-tight">Crawls</h1>
  <p class="mt-1 text-sm text-slate-600 dark:text-slate-400">
    Fetch new and updated documents and agendas from {sources.length > 1 ? "each council's website" : "portland.gov"}. Requests are spaced a couple of seconds apart, so a week of documents takes a few minutes.
  </p>
</div>

{#if loadError}
  <div class="mt-5 rounded-lg border border-rose-200 bg-rose-50 p-4 text-sm text-rose-800 dark:border-rose-900 dark:bg-rose-950/40 dark:text-rose-300">
    Couldn't load crawls: {loadError}
  </div>
{/if}

{#if active}
  <section class="card mt-5 overflow-hidden">
    <div class="flex flex-wrap items-center gap-3 border-b border-slate-100 px-5 py-4 dark:border-slate-800">
      <div class="flex min-w-0 flex-1 items-center gap-3">
      <span class="relative flex size-2.5 shrink-0">
        <span class="absolute inline-flex size-full animate-ping rounded-full bg-sky-400 opacity-75"></span>
        <span class="relative inline-flex size-2.5 rounded-full bg-sky-500"></span>
      </span>
      <div class="min-w-0">
        <p class="font-semibold">{cancelling ? 'Stopping…' : 'Crawling'} · {window_(active)}</p>
        <p class="text-xs text-slate-500 dark:text-slate-400">Started {formatTime(active.startedAt)} · {elapsed}{options(active) ? ` · ${options(active)}` : ''}</p>
      </div>
      </div>
      {#if !config.readOnly}
        <button
          class="ml-auto rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-sm font-medium shadow-sm hover:bg-slate-50 disabled:opacity-50 dark:border-slate-700 dark:bg-slate-900 dark:hover:bg-slate-800"
          onclick={cancel}
          disabled={cancelling}
        >
          Stop crawl
        </button>
      {/if}
    </div>
    <dl class="grid grid-cols-4 divide-x divide-y divide-slate-100 sm:grid-cols-7 sm:divide-y-0 dark:divide-slate-800">
      {#each [['Documents', active.counts.documents], ['Agendas', active.counts.agendas], ['Testimony', active.counts.testimony], ['Index pages', active.counts.indexPages], ['From cache', active.counts.fromCache], ['Errors', active.counts.errors], ['Queued', active.queued]] as [label, value] (label)}
        <div class="px-4 py-3">
          <dt class="label">{label}</dt>
          <dd class="mt-1 text-xl font-semibold tabular-nums {label === 'Errors' && value > 0 ? 'text-rose-700 dark:text-rose-400' : ''}">{value ?? 0}</dd>
        </div>
      {/each}
    </dl>
    <div bind:this={logEl} class="max-h-80 overflow-auto border-t border-slate-100 bg-slate-950 px-4 py-3 font-mono text-xs leading-relaxed text-slate-300 dark:border-slate-800" aria-live="polite">
      {#if log.length === 0}
        <p class="text-slate-500">Waiting for the first page…</p>
      {/if}
      {#each log as e (e.seq)}
        <div class="flex flex-wrap gap-x-3 py-0.5 sm:flex-nowrap">
          <span class="shrink-0 text-slate-500">{new Date(e.time).toLocaleTimeString()}</span>
          <span class="w-14 shrink-0 {e.result === 'error' ? 'text-rose-400' : e.result === 'cached' ? 'text-slate-500' : 'text-emerald-400'}">{e.result}</span>
          <span class="shrink-0 text-slate-400 sm:w-28">{e.kind?.replaceAll('_', ' ')}</span>
          <span class="min-w-0 basis-full break-all sm:basis-auto">{shortUrl(e.url)}{#if e.error}<span class="block text-rose-400">{e.error}</span>{/if}</span>
        </div>
      {/each}
    </div>
  </section>
{/if}

{#if config.loaded && !config.readOnly && !active}
  <form class="card mt-5 p-5" onsubmit={start}>
    <h2 class="text-base font-semibold">Start a crawl</h2>
    <div class="mt-3 flex flex-wrap items-center gap-2" role="group" aria-label="Date range presets">
      {#each presets as p (p.label)}
        <button
          type="button"
          class="rounded-full px-3 py-1 text-xs font-medium ring-1 ring-inset {activePreset === p
            ? 'bg-sky-600 text-white ring-sky-600'
            : 'bg-white text-slate-700 ring-slate-300 hover:bg-slate-50 dark:bg-slate-900 dark:text-slate-300 dark:ring-slate-700 dark:hover:bg-slate-800'}"
          aria-pressed={activePreset === p}
          onclick={() => applyPreset(p)}
        >
          {p.label}
        </button>
      {/each}
      {#if activePreset?.note}
        <span class="text-xs text-slate-500 dark:text-slate-400">{activePreset.note}</span>
      {/if}
    </div>
    <div class="mt-4 grid grid-cols-2 gap-3 {sources.length > 1 ? 'sm:grid-cols-4' : 'sm:grid-cols-3'}">
      {#if sources.length > 1}
        <label class="col-span-2 sm:col-span-1">
          <span class="label">Source</span>
          <select class="input mt-1" bind:value={adapter}>
            <option value="">Every source</option>
            {#each sources as x (x.id)}<option value={x.id}>{x.name}</option>{/each}
          </select>
        </label>
      {/if}
      <label>
        <span class="label">Meetings from</span>
        <input class="input mt-1" type="date" required bind:value={since} />
      </label>
      <label>
        <span class="label">Meetings to</span>
        <input class="input mt-1" type="date" bind:value={until} min={since} />
      </label>
      <label class="col-span-2 sm:col-span-1">
        <span class="label">Stop after</span>
        <input class="input mt-1" type="number" min="1" placeholder="No limit" bind:value={limit} />
      </label>
    </div>
    <div class="mt-4 flex flex-col gap-2 text-sm">
      <label class="flex items-start gap-2">
        <input type="checkbox" class="mt-0.5 size-4 accent-sky-600" bind:checked={testimony} />
        <span>Include written testimony <span class="text-slate-500 dark:text-slate-400">(some documents have hundreds of entries, which adds time)</span></span>
      </label>
      <label class="flex items-start gap-2">
        <input type="checkbox" class="mt-0.5 size-4 accent-sky-600" bind:checked={files} />
        <span>Download attached files <span class="text-slate-500 dark:text-slate-400">(PDFs, some over 70 MB)</span></span>
      </label>
      <label class="flex items-start gap-2">
        <input type="checkbox" class="mt-0.5 size-4 accent-sky-600" bind:checked={refresh} />
        <span>Refetch documents fetched in the last 24 hours</span>
      </label>
    </div>
    {#if formError}
      <p class="mt-3 text-sm text-rose-700 dark:text-rose-400">{formError}</p>
    {/if}
    <div class="mt-5 flex items-center gap-3">
      <button
        type="submit"
        disabled={starting}
        class="shrink-0 rounded-lg bg-sky-600 px-4 py-2 text-sm font-semibold whitespace-nowrap text-white shadow-sm hover:bg-sky-500 disabled:opacity-60"
      >
        {starting ? 'Starting…' : 'Start crawl'}
      </button>
      <span class="text-xs text-slate-500 dark:text-slate-400">One crawl runs at a time. You can leave this page; it keeps running.</span>
    </div>
  </form>
{:else if config.loaded && config.serverReadOnly}
  <p class="mt-5 rounded-lg border border-slate-200 bg-white p-4 text-sm text-slate-600 dark:border-slate-800 dark:bg-slate-900 dark:text-slate-400">
    This server is read-only, so crawls can't be started here. Run <code>civic crawl</code> from the command line.
  </p>
{/if}

<section class="mt-8">
  <h2 class="text-base font-semibold">History</h2>
  {#if runs.length === 0}
    <p class="mt-3 text-sm text-slate-500 dark:text-slate-400">No crawls recorded yet. Crawls from the command line show up here too.</p>
  {:else}
    <ul class="card mt-3 divide-y divide-slate-100 dark:divide-slate-800">
      {#each runs as r (r.id)}
        <li>
          <button class="flex w-full flex-col gap-2 px-4 py-3 text-left sm:flex-row sm:items-center sm:gap-4 hover:bg-slate-50 dark:hover:bg-slate-800/50" onclick={() => (expanded = expanded === r.id ? null : r.id)} aria-expanded={expanded === r.id}>
            <span class="inline-flex w-24 shrink-0 justify-center self-start rounded-full sm:self-auto px-2 py-0.5 text-xs font-medium ring-1 ring-inset {statusTone[r.status] ?? statusTone.interrupted}">{human(r.status)}</span>
            <span class="min-w-0 flex-1">
              <span class="block text-sm font-medium">{window_(r)}</span>
              <span class="block text-xs text-slate-500 dark:text-slate-400">
                {formatTime(r.startedAt)} · {r.trigger === 'cli' ? 'command line' : 'web'}{r.finishedAt ? ` · ${duration(r.startedAt, r.finishedAt)}` : ''}{options(r) ? ` · ${options(r)}` : ''}
              </span>
            </span>
            <span class="flex gap-4 text-xs text-slate-600 tabular-nums dark:text-slate-300">
              <span><b class="font-semibold">{r.counts.documents}</b> docs</span>
              <span><b class="font-semibold">{r.counts.agendas ?? 0}</b> agendas</span>
              <span><b class="font-semibold">{r.counts.testimony}</b> testimony</span>
              <span class={r.counts.errors ? 'text-rose-700 dark:text-rose-400' : ''}><b class="font-semibold">{r.counts.errors}</b> {r.counts.errors === 1 ? 'error' : 'errors'}</span>
            </span>
          </button>
          {#if expanded === r.id}
            <div class="space-y-3 border-t border-slate-100 bg-slate-50/60 px-4 py-3 text-sm dark:border-slate-800 dark:bg-slate-950/40">
              <p class="text-slate-600 dark:text-slate-400">
                {r.counts.indexPages} index pages, {r.counts.fromCache} pages from cache{r.counts.files ? `, ${r.counts.files} files` : ''}.
              </p>
              {#if r.error}<p class="text-rose-700 dark:text-rose-400">Failed: {r.error}</p>{/if}
              {#if r.status === 'with_errors'}<p class="text-orange-800 dark:text-orange-300">The crawl finished, but {r.counts.errors === 1 ? '1 page' : `${r.counts.errors} pages`} could not be fetched or read, so some documents in this range may be missing or out of date. Running the same crawl again retries them.</p>{/if}
              {#if Object.keys(r.unresolved).length}
                <div>
                  <p class="font-medium">Names that matched no one in the roster</p>
                  <p class="mt-1 text-slate-600 dark:text-slate-400">
                    {Object.entries(r.unresolved).map(([n, c]) => `${n} (${c})`).join(', ')}
                  </p>
                </div>
              {/if}
              {#if r.errors.length}
                <div>
                  <p class="font-medium">Errors</p>
                  <ul class="mt-1 max-h-48 space-y-1 overflow-auto font-mono text-xs break-all text-rose-700 dark:text-rose-400">
                    {#each r.errors as err, i (i)}<li>{err}</li>{/each}
                  </ul>
                </div>
              {/if}
              {#if r.status === 'running'}<p class="text-slate-500">Running from {r.trigger === 'cli' ? 'the command line' : 'another window'}; totals appear when it finishes.</p>{/if}
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</section>
