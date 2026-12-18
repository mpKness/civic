<script>
  import { untrack } from 'svelte';
  import { getJSON } from '../lib/api.js';
  import { route, navigate } from '../lib/router.svelte.js';
  import { formatDate, human, today } from '../lib/format.js';
  import { council, scope, many, shortPlace, current } from '../lib/council.svelte.js';
  import { docOutcome, shortDate } from '../lib/outcome.js';
  import { myDistrict } from '../lib/myarea.svelte.js';
  import TopicTag from '../lib/TopicTag.svelte';
  import OutcomePill from '../lib/OutcomePill.svelte';
  import VoteBar from '../lib/VoteBar.svelte';
  import ProgressTrack from '../lib/ProgressTrack.svelte';

  const PAGE = 50;
  const todayStr = today();

  // Filters live in the URL so a filtered list can be bookmarked or shared.
  let q = $state(route.query.get('q') ?? '');
  let status = $state(route.query.get('status') ?? '');
  let type = $state(route.query.get('type') ?? '');
  let since = $state(route.query.get('since') ?? '');
  let until = $state(route.query.get('until') ?? '');
  let area = $state(route.query.get('area') ?? '');
  let view = $state(route.query.get('view') ?? '');
  let topic = $state(route.query.get('topic') ?? '');
  let more_ = $state(Boolean(route.query.get('status') || route.query.get('type') || route.query.get('since') || route.query.get('until') || route.query.get('area')));
  let layer = $derived(current()?.kind === 'regional' ? 'metro_district' : 'council_district');
  let district = $derived(myDistrict(layer));
  let nearMe = $derived(district ? `${layer}:${district}` : '');

  let facets = $state({ statuses: [], docTypes: [], areas: [], topics: [] });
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

  let filters = $derived({ q: debounced.trim(), status, type, area, since, until, view, topic });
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
    q = debounced = status = type = area = since = until = view = topic = '';
  }

  // Quick filters: each sets one thing and clears the others it conflicts with.
  let chip = $derived(view ? view : status === 'passed' || status === 'failed' ? status : area && area === nearMe ? 'near' : '');
  function pick(c) {
    if (c === chip) c = '';
    view = ['upcoming', 'close', 'emergency'].includes(c) ? c : '';
    status = c === 'passed' || c === 'failed' ? c : status === 'passed' || status === 'failed' ? '' : status;
    if (c === 'near') area = nearMe;
    else if (area === nearMe) area = '';
  }
  const chips = [
    ['', 'All'],
    ['upcoming', 'Coming up'],
    ['passed', 'Passed'],
    ['failed', 'Failed'],
    ['close', 'Close votes'],
    ['emergency', 'Emergency'],
  ];
  const chipOn = 'bg-slate-900 text-white dark:bg-white dark:text-slate-900 border-transparent';
  const chipOff = 'bg-white text-slate-700 border-slate-300 hover:bg-slate-50 dark:bg-slate-900 dark:text-slate-300 dark:border-slate-700 dark:hover:bg-slate-800';

  // Group rows under "Coming up" and week headings.
  function weekOf(d) {
    const [y, m, dd] = d.split('-').map(Number);
    const t = new Date(Date.UTC(y, m - 1, dd));
    t.setUTCDate(t.getUTCDate() - ((t.getUTCDay() + 6) % 7));
    return t.toISOString().slice(0, 10);
  }
  let groups = $derived.by(() => {
    const out = [];
    for (const d of docs) {
      const key = !d.lastActivity ? 'none' : d.lastActivity > todayStr ? 'upcoming' : weekOf(d.lastActivity);
      if (!out.length || out.at(-1).key !== key) out.push({ key, docs: [] });
      out.at(-1).docs.push(d);
    }
    return out;
  });
  const groupLabel = (k) => (k === 'upcoming' ? 'Coming up' : k === 'none' ? 'No date' : k === weekOf(todayStr) ? 'This week' : `Week of ${shortDate(k)}`);
</script>

<div class="flex flex-wrap items-end justify-between gap-3">
  <div>
    <h1 class="text-2xl font-semibold tracking-tight">Documents</h1>
    <p class="mt-1 text-sm text-slate-600 dark:text-slate-400">Everything the council has acted on or will act on, newest first.</p>
  </div>
  <label class="w-full sm:w-96">
    <span class="sr-only">Search</span>
    <input class="input" type="search" placeholder="Search titles or numbers" bind:value={q} />
  </label>
</div>

<div class="mt-5 flex flex-wrap items-center gap-2" role="group" aria-label="Quick filters">
  {#each chips as [k, label] (k)}
    <button class="rounded-full border px-3.5 py-1.5 text-sm font-medium {chip === k ? chipOn : chipOff}" aria-pressed={chip === k} onclick={() => pick(k)}>{label}</button>
  {/each}
  {#if nearMe}
    <button class="rounded-full border px-3.5 py-1.5 text-sm font-medium {chip === 'near' ? chipOn : chipOff}" aria-pressed={chip === 'near'} onclick={() => pick('near')}>Near me · District {district}</button>
  {:else}
    <a href="/councilors" class="rounded-full border border-dashed border-slate-300 px-3.5 py-1.5 text-sm font-medium text-slate-600 hover:no-underline dark:border-slate-700 dark:text-slate-400">Near me…</a>
  {/if}
  <button class="ml-auto text-sm font-medium text-sky-700 hover:underline dark:text-sky-400" aria-expanded={more_} onclick={() => (more_ = !more_)}>{more_ ? 'Fewer filters ▴' : 'More filters ▾'}</button>
</div>

{#if facets.topics?.length}
  <div class="mt-3 flex flex-wrap items-center gap-1.5" role="group" aria-label="Topics">
    <span class="mr-1 text-xs text-slate-500 dark:text-slate-400">Topics</span>
    {#each facets.topics as t (t.key)}
      <button class="rounded-md {topic === t.key ? 'ring-2 ring-slate-900 ring-offset-1 dark:ring-white dark:ring-offset-slate-950' : ''}" aria-pressed={topic === t.key} onclick={() => (topic = topic === t.key ? '' : t.key)}>
        <TopicTag topic={t} count={t.count} />
      </button>
    {/each}
  </div>
{/if}

{#if more_}
<div class="card mt-4 grid grid-cols-2 gap-3 p-4 lg:grid-cols-5">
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
{/if}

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
  <div aria-busy={loading}>
    {#each groups as g, gi (g.key + gi)}
      <h2 class="label mt-6 mb-2 {g.key === 'upcoming' ? 'text-sky-700 dark:text-sky-400' : ''}">{groupLabel(g.key)}</h2>
      <ul class="card divide-y divide-slate-100 dark:divide-slate-800">
        {#each g.docs as d (d.number)}
          {@const o = docOutcome(d)}
          <li>
            <a href="/documents/{encodeURIComponent(d.number)}" class="group grid grid-cols-1 gap-2 px-4 py-3.5 text-inherit hover:bg-slate-50 hover:no-underline sm:grid-cols-[6.5rem_minmax(0,1fr)_9rem] sm:items-center sm:gap-4 lg:grid-cols-[6.5rem_minmax(0,1fr)_10rem_9rem] dark:hover:bg-slate-800/50">
              <div class="flex items-center gap-2 sm:flex-col sm:items-start sm:gap-0.5">
                <span class="block truncate font-mono text-sm font-medium text-slate-900 dark:text-slate-100" title={d.number}>{d.number}</span>
                <span class="text-xs text-slate-500 dark:text-slate-400">{labelled && d.council ? `${councilLabel(d.council)} · ` : ''}{human(d.docType)}</span>
              </div>
              <div class="min-w-0">
                <p class="line-clamp-2 text-sm font-semibold text-slate-800 group-hover:text-sky-700 dark:text-slate-200 dark:group-hover:text-sky-400">
                  {#if d.emergency}<span class="mr-1.5 rounded bg-amber-100 px-1.5 py-0.5 align-[1px] text-[11px] font-semibold text-amber-900 dark:bg-amber-500/15 dark:text-amber-300">Emergency</span>{/if}{d.shortTitle || d.cleanTitle || d.title}
                </p>
                <p class="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-slate-500 dark:text-slate-400">
                  <TopicTag topic={d.topic} />
                  {#if d.lastActivity}<span>{d.lastActivity > todayStr ? 'Scheduled' : 'Last action'} {shortDate(d.lastActivity)}</span>{/if}
                  {#each d.districts ?? [] as dist (dist)}<span>· District {dist}</span>{/each}
                </p>
              </div>
              <div class="hidden lg:block"><ProgressTrack doc={d} /></div>
              <div class="flex items-center gap-3 sm:block sm:text-right">
                <OutcomePill key={o.key} label={o.label} title={d.statusRaw} />
                <VoteBar tally={d.tally} label={false} class="mt-2 w-24 sm:ml-auto" />
              </div>
            </a>
          </li>
        {/each}
      </ul>
    {/each}
    {#if loading}
      <p class="px-4 py-6 text-center text-sm text-slate-500">Loading…</p>
    {/if}
  </div>
  {#if more && !loading}
    <div class="mt-4 text-center">
      <button class="btn" onclick={() => load({ ...filters, council: councilScope }, docs.length)}>Load more</button>
    </div>
  {/if}
{/if}
