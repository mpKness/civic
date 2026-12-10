<script>
  import { untrack } from 'svelte';
  import { getJSON } from '../lib/api.js';
  import { route, navigate } from '../lib/router.svelte.js';
  import { formatDate, today } from '../lib/format.js';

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

  let filters = $derived({ body, since, until });
  let filtered = $derived(Object.values(filters).some(Boolean));

  $effect(() => {
    const f = filters;
    untrack(() => {
      const s = new URLSearchParams(Object.entries(f).filter(([, v]) => v)).toString();
      navigate('/meetings' + (s ? '?' + s : ''), { replace: true });
      load(f, 0);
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
<p class="mt-1 text-sm text-slate-600 dark:text-slate-400">Council and committee meetings where documents were heard, newest first.</p>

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
      <p class="mt-2 text-sm text-slate-600 dark:text-slate-400">Meetings come from document histories. Run a crawl to fill the database.</p>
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
                <span class="font-medium text-slate-800 group-hover:text-sky-700 dark:text-slate-200 dark:group-hover:text-sky-400">{m.body}</span>
                <span class="text-xs text-slate-500 dark:text-slate-400">
                  {m.items} {m.items === 1 ? 'document' : 'documents'}{m.rollCalls ? ` · ${m.rollCalls} roll ${m.rollCalls === 1 ? 'call' : 'calls'}` : ''}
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
      <button class="rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-medium shadow-sm hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-900 dark:hover:bg-slate-800" onclick={() => load(filters, meetings.length)}>Load more</button>
    </div>
  {/if}
  <p class="mt-3 text-xs text-slate-500 dark:text-slate-400">Only meetings where a document in the database was heard are listed; agendas themselves aren't fetched.</p>
{/if}
