<script>
  import { untrack } from 'svelte';
  import { getJSON } from '../lib/api.js';
  import { route, navigate } from '../lib/router.svelte.js';
  import { formatDate, human, today } from '../lib/format.js';
  import StatusBadge from '../lib/StatusBadge.svelte';
  import { council, scope, many, shortPlace } from '../lib/council.svelte.js';

  const PAGE = 50;
  const todayStr = today();

  // Filters live in the URL so a filtered list can be bookmarked or shared.
  let q = $state(route.query.get('q') ?? '');
  let status = $state(route.query.get('status') ?? '');
  let type = $state(route.query.get('type') ?? '');
  let since = $state(route.query.get('since') ?? '');
  let until = $state(route.query.get('until') ?? '');
  let area = $state(route.query.get('area') ?? '');

  let facets = $state({ statuses: [], docTypes: [], areas: [] });
  const layerLabels = { council_district: 'Council districts', metro_district: 'Metro districts', neighborhood: 'Neighborhoods', area: 'Areas', citywide: 'Citywide' };
  let areaGroups = $derived.by(() => {
    const groups = new Map();
    for (const a of facets.areas ?? []) groups.set(a.layer, [...(groups.get(a.layer) ?? []), a]);
    return [...groups];
  });
  let docs = $state([]);
  let more = $state(false);
  let loading = $state(true);
  let error = $state('');
  let debounced = $state(q);
  let seq = 0;

  let councilScope = $derived(scope(true));
  // Label rows with their council while every council is listed.
  let labelled = $derived(councilScope === '' && many());
  const councilLabel = (slug) => {
    const c = council.list.find((c) => c.slug === slug);
    return c ? shortPlace(c.jurisdiction) : '';
  };

  let fseq = 0;
  $effect(() => {
    const c = councilScope;
    if (!council.ready) return;
    const mine = ++fseq;
    getJSON('/api/facets', { council: c })
      .then((f) => mine === fseq && (facets = f))
      .catch(() => {});
  });

  $effect(() => {
    const value = q;
    const t = setTimeout(() => (debounced = value), 250);
    return () => clearTimeout(t);
  });

  let filters = $derived({ q: debounced.trim(), status, type, area, since, until });
  let filtered = $derived(Object.values(filters).some(Boolean));

  $effect(() => {
    const f = filters;
    const c = councilScope;
    if (!council.ready) return;
    untrack(() => {
      const params = new URLSearchParams(Object.entries(f).filter(([, v]) => v));
      const s = params.toString();
      navigate('/documents' + (s ? '?' + s : ''), { replace: true });
      load({ ...f, council: c }, 0);
    });
  });

  async function load(f, offset) {
    const mine = ++seq;
    loading = true;
    error = '';
    try {
      const res = await getJSON('/api/documents', { ...f, limit: PAGE, offset });
      if (mine !== seq) return;
      docs = offset === 0 ? res.documents : [...docs, ...res.documents];
      more = res.more;
    } catch (e) {
      if (mine === seq) error = e.message;
    } finally {
      if (mine === seq) loading = false;
    }
  }

  function clear() {
    q = debounced = status = type = area = since = until = '';
  }
</script>

<div class="flex flex-wrap items-end justify-between gap-3">
  <div>
    <h1 class="text-2xl font-semibold tracking-tight">Documents</h1>
    <p class="mt-1 text-sm text-slate-600 dark:text-slate-400">Ordinances, resolutions and reports, most recent activity first.</p>
  </div>
</div>

<div class="card mt-5 grid grid-cols-2 gap-3 p-4 lg:grid-cols-[2fr_1fr_1fr_1fr_1fr_1fr]">
  <label class="col-span-2 lg:col-span-1">
    <span class="label">Search</span>
    <input class="input mt-1" type="search" placeholder="Title, document or ordinance number" bind:value={q} />
  </label>
  <label>
    <span class="label">Status</span>
    <select class="input mt-1" bind:value={status}>
      <option value="">Any</option>
      {#each facets.statuses as s (s)}<option value={s}>{human(s)}</option>{/each}
    </select>
  </label>
  <label>
    <span class="label">Type</span>
    <select class="input mt-1" bind:value={type}>
      <option value="">Any</option>
      {#each facets.docTypes as t (t)}<option value={t}>{human(t)}</option>{/each}
    </select>
  </label>
  <label>
    <span class="label">Area of the city</span>
    <select class="input mt-1" bind:value={area}>
      <option value="">Anywhere</option>
      {#if area && !(facets.areas ?? []).some((a) => a.key === area)}<option value={area}>{area.split(':').slice(1).join(':')}</option>{/if}
      {#each areaGroups as [layer, items] (layer)}
        <optgroup label={layerLabels[layer] ?? layer}>
          {#each items as a (a.key)}<option value={a.key}>{a.label} ({a.documents})</option>{/each}
        </optgroup>
      {/each}
    </select>
  </label>
  <label>
    <span class="label">Active from</span>
    <input class="input mt-1" type="date" bind:value={since} />
  </label>
  <label>
    <span class="label">Active to</span>
    <input class="input mt-1" type="date" bind:value={until} />
  </label>
</div>

{#if error}
  <div class="mt-5 rounded-lg border border-rose-200 bg-rose-50 p-4 text-sm text-rose-800 dark:border-rose-900 dark:bg-rose-950/40 dark:text-rose-300">
    Couldn't load documents: {error}
  </div>
{:else if !loading && docs.length === 0}
  <div class="card mt-5 p-10 text-center">
    {#if filtered}
      <p class="font-medium">No documents match these filters.</p>
      <button class="mt-3 text-sm font-medium text-sky-700 hover:underline dark:text-sky-400" onclick={clear}>Clear filters</button>
    {:else}
      <p class="font-medium">No documents yet.</p>
      <p class="mt-2 text-sm text-slate-600 dark:text-slate-400">
        Run <code class="rounded bg-slate-100 px-1.5 py-0.5 dark:bg-slate-800">civic crawl --since 2026-01-01</code> to fill the database.
      </p>
    {/if}
  </div>
{:else}
  <ul class="card mt-5 divide-y divide-slate-100 dark:divide-slate-800" aria-busy={loading}>
    {#each docs as d (d.number)}
      <li>
        <a href="/documents/{encodeURIComponent(d.number)}" class="group flex flex-col gap-2 px-4 py-3.5 text-inherit hover:bg-slate-50 hover:no-underline sm:flex-row sm:items-start sm:gap-4 dark:hover:bg-slate-800/50">
          <div class="flex shrink-0 items-center gap-2 sm:w-28 sm:flex-col sm:items-start sm:gap-1">
            <span class="font-mono text-sm font-medium text-slate-900 dark:text-slate-100">{d.number}</span>
            <span class="text-xs text-slate-500 dark:text-slate-400">{labelled && d.council ? `${councilLabel(d.council)} · ` : ''}{human(d.docType)}</span>
          </div>
          <div class="min-w-0 flex-1">
            <p class="line-clamp-2 text-sm font-medium text-slate-800 group-hover:text-sky-700 dark:text-slate-200 dark:group-hover:text-sky-400">{d.title}</p>
            {#if d.lastActivity}
              <p class="mt-1 text-xs text-slate-500 dark:text-slate-400">
                {d.lastActivity > todayStr ? 'Scheduled' : 'Last action'} {formatDate(d.lastActivity)}
              </p>
            {/if}
          </div>
          <StatusBadge status={d.status} text={d.statusRaw} />
        </a>
      </li>
    {/each}
    {#if loading}
      <li class="px-4 py-6 text-center text-sm text-slate-500">Loading…</li>
    {/if}
  </ul>
  {#if more && !loading}
    <div class="mt-4 text-center">
      <button class="rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-medium shadow-sm hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-900 dark:hover:bg-slate-800" onclick={() => load({ ...filters, council: councilScope }, docs.length)}>
        Load more
      </button>
    </div>
  {/if}
{/if}
