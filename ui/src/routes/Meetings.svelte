<script>
  import { untrack } from 'svelte';
  import { getJSON } from '../lib/api.js';
  import { route, navigate } from '../lib/router.svelte.js';
  import { formatDate, formatClock, human, today } from '../lib/format.js';
  import { council, scope, many, shortPlace } from '../lib/council.svelte.js';

  const PAGE = 50;
  const todayStr = today();

  let body = $state(route.query.get('body') ?? '');
  let since = $state(route.query.get('since') ?? '');
  let until = $state(route.query.get('until') ?? '');

  let meetings = $state([]);
  let bodies = $state([]);
  let more = $state(false);
  let loading = $state(true);
  let error = $state('');
  let seq = 0;

  // Upcoming meetings with agendas, soonest first, shown above the list.
  let upcoming = $state([]);
  let useq = 0;
  $effect(() => {
    const c = scope(true);
    if (!council.ready) return;
    const mine = ++useq;
    getJSON('/api/meetings', { since: todayStr, order: 'asc', preview: 5, limit: 12, council: c })
      .then((r) => mine === useq && (upcoming = r.meetings.filter((m) => (m.agendaItems > 0 || m.items > 0) && !m.status)))
      .catch(() => {});
  });

  let filters = $derived({ body, since, until });
  let filtered = $derived(Object.values(filters).some(Boolean));
  let councilScope = $derived(scope(true));
  // Label rows with their council while every council is listed.
  let labelled = $derived(councilScope === '' && many());
  const councilLabel = (slug) => {
    const c = council.list.find((c) => c.slug === slug);
    return c ? shortPlace(c.jurisdiction) : '';
  };

  // Switching council drops a committee filter from the old one.
  let lastScope = scope(true);
  $effect(() => {
    const c = councilScope;
    untrack(() => {
      if (c !== lastScope && body) body = '';
      lastScope = c;
    });
  });

  $effect(() => {
    const f = filters;
    const c = councilScope;
    if (!council.ready) return;
    untrack(() => {
      const s = new URLSearchParams(Object.entries(f).filter(([, v]) => v)).toString();
      navigate('/meetings' + (s ? '?' + s : ''), { replace: true });
      load({ ...f, council: c }, 0);
    });
  });

  async function load(f, offset) {
    const mine = ++seq;
    loading = true;
    error = '';
    try {
      const res = await getJSON('/api/meetings', { ...f, limit: PAGE, offset });
      if (mine !== seq) return;
      meetings = offset === 0 ? res.meetings : [...meetings, ...res.meetings];
      bodies = res.bodies;
      more = res.more;
    } catch (e) {
      if (mine === seq) error = e.message;
    } finally {
      if (mine === seq) loading = false;
    }
  }

  // Group rows by date so a day's council and committee meetings sit together.
  let days = $derived.by(() => {
    const out = [];
    for (const m of meetings) {
      if (out.length && out.at(-1).date === m.date) out.at(-1).meetings.push(m);
      else out.push({ date: m.date, meetings: [m] });
    }
    return out;
  });
</script>

<h1 class="text-2xl font-semibold tracking-tight">Meetings</h1>
<p class="mt-1 text-sm text-slate-600 dark:text-slate-400">Council and committee meetings, newest first. Agendas are published about a week ahead.</p>

{#if upcoming.length && !filtered}
  <section class="mt-5">
    <h2 class="label">Coming up</h2>
    <ul class="mt-2 grid gap-3 md:grid-cols-2">
      {#each upcoming as m (m.path)}
        <li class="card flex flex-col p-4">
          <a href={m.path} class="group text-inherit hover:no-underline">
            <p class="text-xs font-medium text-sky-700 dark:text-sky-400">{formatDate(m.date)}{m.startsAt ? `, ${formatClock(m.startsAt)}` : ''}</p>
            <p class="font-semibold text-slate-800 group-hover:text-sky-700 dark:text-slate-200 dark:group-hover:text-sky-400">{#if labelled && m.council}<span class="mr-1.5 text-slate-500 dark:text-slate-400">{councilLabel(m.council)}</span>{/if}{m.body}</p>
          </a>
          {#if !m.agendaItems}
            <p class="mt-1 text-xs text-slate-500 dark:text-slate-400">Agenda not published yet. Documents scheduled so far:</p>
          {/if}
          {#if m.preview?.length}
            <ul class="mt-2 space-y-1.5 text-sm">
              {#each m.preview as p, i (i)}
                <li class="flex gap-2">
                  <span class="mt-0.5 shrink-0 font-mono text-xs text-slate-500 dark:text-slate-400" title={human(p.docType)}>{p.number}</span>
                  {#if p.document}
                    <a href="/documents/{encodeURIComponent(p.document)}" class="line-clamp-1 text-slate-700 dark:text-slate-300">{p.title}</a>
                  {:else}
                    <span class="line-clamp-1 text-slate-700 dark:text-slate-300">{p.title}</span>
                  {/if}
                </li>
              {/each}
            </ul>
          {/if}
          <a href={m.path} class="mt-auto pt-3 text-xs font-medium">
            {#if !m.agendaItems}
              {m.items > (m.preview?.length ?? 0) ? `See all ${m.items} scheduled documents →` : 'See the meeting →'}
            {:else}
              {m.agendaItems > (m.preview?.length ?? 0) ? `See all ${m.agendaItems} agenda items →` : 'See the agenda →'}
            {/if}
          </a>
        </li>
      {/each}
    </ul>
  </section>
{/if}

<div class="card mt-5 grid grid-cols-2 gap-3 p-4 lg:grid-cols-[2fr_1fr_1fr]">
  <label class="col-span-2 lg:col-span-1">
    <span class="label">Body</span>
    <select class="input mt-1" bind:value={body}>
      <option value="">All bodies</option>
      {#each bodies as b (b.slug)}<option value={b.slug}>{b.name}</option>{/each}
    </select>
  </label>
  <label>
    <span class="label">From</span>
    <input class="input mt-1" type="date" bind:value={since} />
  </label>
  <label>
    <span class="label">To</span>
    <input class="input mt-1" type="date" bind:value={until} />
  </label>
</div>

{#if error}
  <div class="mt-5 rounded-lg border border-rose-200 bg-rose-50 p-4 text-sm text-rose-800 dark:border-rose-900 dark:bg-rose-950/40 dark:text-rose-300">Couldn't load meetings: {error}</div>
{:else if !loading && meetings.length === 0}
  <div class="card mt-5 p-10 text-center">
    {#if filtered}
      <p class="font-medium">No meetings match these filters.</p>
      <button class="mt-3 text-sm font-medium text-sky-700 hover:underline dark:text-sky-400" onclick={() => (body = since = until = '')}>Clear filters</button>
    {:else}
      <p class="font-medium">No meetings yet.</p>
      <p class="mt-2 text-sm text-slate-600 dark:text-slate-400">Meetings come from agendas and document histories. Run a crawl to fill the database.</p>
    {/if}
  </div>
{:else}
  <ol class="card mt-5 divide-y divide-slate-100 dark:divide-slate-800" aria-busy={loading}>
    {#each days as d (d.date)}
      <li class="flex flex-col gap-1 px-4 py-3 sm:flex-row sm:gap-4">
        <div class="shrink-0 sm:w-36 sm:pt-2">
          <p class="text-sm font-semibold">{formatDate(d.date)}</p>
          {#if d.date > todayStr}<p class="text-xs text-sky-700 dark:text-sky-400">Scheduled</p>{/if}
        </div>
        <ul class="min-w-0 flex-1 space-y-1">
          {#each d.meetings as m (m.path)}
            <li>
              <a href={m.path} class="group -mx-2 flex flex-wrap items-baseline justify-between gap-x-4 gap-y-0.5 rounded-md px-2 py-1.5 text-inherit hover:bg-slate-50 hover:no-underline dark:hover:bg-slate-800/50">
                <span class="font-medium text-slate-800 group-hover:text-sky-700 dark:text-slate-200 dark:group-hover:text-sky-400">
                  {#if labelled && m.council}<span class="mr-1.5 rounded bg-slate-100 px-1.5 py-0.5 text-xs font-medium text-slate-600 dark:bg-slate-800 dark:text-slate-300">{councilLabel(m.council)}</span>{/if}{m.body}
                </span>
                <span class="text-xs text-slate-500 dark:text-slate-400">
                  {#if m.items === 0 && m.agendaItems > 0}
                    {m.agendaItems} agenda {m.agendaItems === 1 ? 'item' : 'items'}
                  {:else}
                    {m.items} {m.items === 1 ? 'document' : 'documents'}{m.rollCalls ? ` · ${m.rollCalls} roll ${m.rollCalls === 1 ? 'call' : 'calls'}` : ''}
                  {/if}
                </span>
              </a>
            </li>
          {/each}
        </ul>
      </li>
    {/each}
    {#if loading}<li class="px-4 py-6 text-center text-sm text-slate-500">Loading…</li>{/if}
  </ol>
  {#if more && !loading}
    <div class="mt-4 text-center">
      <button class="rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-medium shadow-sm hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-900 dark:hover:bg-slate-800" onclick={() => load({ ...filters, council: councilScope }, meetings.length)}>Load more</button>
    </div>
  {/if}
  <p class="mt-3 text-xs text-slate-500 dark:text-slate-400">Meetings come from fetched agendas and from the histories of documents in the database.</p>
{/if}
