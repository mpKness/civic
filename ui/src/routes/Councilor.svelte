<script>
  import { untrack } from 'svelte';
  import { getJSON } from '../lib/api.js';
  import { route, navigate } from '../lib/router.svelte.js';
  import { formatDate, human } from '../lib/format.js';
  import { coverage, summary, joinRanges } from '../lib/coverage.svelte.js';

  let { slug } = $props();

  const PAGE = 100;
  let q = $state(route.query.get('q') ?? '');
  let since = $state(route.query.get('since') ?? '');
  let until = $state(route.query.get('until') ?? '');
  let debounced = $state(q);

  let c = $state(null);
  let error = $state(null);
  let loading = $state(true);
  let shown = $state(PAGE);
  let seq = 0;

  $effect(() => {
    const value = q;
    const t = setTimeout(() => (debounced = value), 250);
    return () => clearTimeout(t);
  });

  let filters = $derived({ q: debounced.trim(), since, until });
  let filtered = $derived(Object.values(filters).some(Boolean));

  $effect(() => {
    const f = filters;
    untrack(() => {
      const params = new URLSearchParams(Object.entries(f).filter(([, v]) => v)).toString();
      navigate(`/councilors/${slug}` + (params ? '?' + params : ''), { replace: true });
      load(f);
    });
  });

  async function load(f) {
    const mine = ++seq;
    loading = true;
    try {
      const res = await getJSON('/api/councilors/' + encodeURIComponent(slug), f);
      if (mine !== seq) return;
      c = res;
      error = null;
      shown = PAGE;
      document.title = `${res.name} · civic`;
    } catch (e) {
      if (mine === seq) error = e;
    } finally {
      if (mine === seq) loading = false;
    }
  }

  const valueTone = {
    yes: 'text-emerald-700 dark:text-emerald-400',
    no: 'text-rose-700 dark:text-rose-400',
  };
  const valueLabel = { yes: 'Yes', no: 'No', absent: 'Absent', abstain: 'Abstained', recused: 'Recused', excused: 'Excused' };

  let seat = $derived(c?.memberships[0]);
  let pct = $derived(c && c.stats.majorityOf ? Math.round((100 * c.stats.withMajority) / c.stats.majorityOf) : null);
</script>

<a href="/councilors" class="text-sm font-medium">← All councilors</a>

{#if error && !c}
  <div class="card mt-4 p-8 text-center">
    {#if error.status === 404}
      <p class="font-medium">There's no one called "{slug}" in the roster.</p>
    {:else}
      <p class="font-medium text-rose-700 dark:text-rose-400">Couldn't load this councilor: {error.message}</p>
    {/if}
  </div>
{:else if !c}
  <div class="mt-4 animate-pulse space-y-3">
    <div class="h-8 w-64 rounded bg-slate-200 dark:bg-slate-800"></div>
    <div class="h-24 rounded-xl bg-slate-200 dark:bg-slate-800"></div>
    <div class="h-64 rounded-xl bg-slate-200 dark:bg-slate-800"></div>
  </div>
{:else}
  <header class="mt-4">
    <h1 class="text-2xl font-semibold tracking-tight">{c.name}</h1>
    {#if seat}
      <p class="mt-1 text-slate-600 dark:text-slate-400">
        {human(seat.role)}{seat.district ? `, District ${seat.district}` : ''} · {seat.body}
        <span class="text-slate-500">· {seat.end ? `${formatDate(seat.start)} to ${formatDate(seat.end)}` : `since ${formatDate(seat.start)}`}</span>
      </p>
    {/if}
    {#each c.memberships.slice(1) as m, i (i)}
      <p class="text-sm text-slate-500 dark:text-slate-400">{human(m.role)} · {m.body}</p>
    {/each}
  </header>

  <div class="card mt-5 grid grid-cols-2 gap-3 p-4 sm:grid-cols-[2fr_1fr_1fr]">
    <label class="col-span-2 sm:col-span-1">
      <span class="label">Document</span>
      <input class="input mt-1" type="search" placeholder="Title, document or ordinance number" bind:value={q} />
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

  {#if summary(coverage.data)}
    <p class="mt-4 text-xs text-slate-500 dark:text-slate-400">
      These counts cover only what's in the database. {summary(coverage.data)}{coverage.data.gaps.length ? `, except ${joinRanges(coverage.data.gaps)}` : ''}.
    </p>
  {/if}

  <section class="mt-3 grid grid-cols-2 gap-3 sm:grid-cols-4 lg:grid-cols-6" aria-busy={loading}>
    <div class="card p-4">
      <p class="label">Roll calls</p>
      <p class="mt-1 text-2xl font-semibold tabular-nums">{c.stats.rollCalls}</p>
    </div>
    {#each c.stats.values as v (v.value)}
      <div class="card p-4">
        <p class="label">{valueLabel[v.value] ?? human(v.value)}</p>
        <p class="mt-1 text-2xl font-semibold tabular-nums {valueTone[v.value] ?? ''}">{v.count}</p>
      </div>
    {/each}
    <div class="card p-4">
      <p class="label">Motions</p>
      <p class="mt-1 text-sm"><span class="text-2xl font-semibold tabular-nums">{c.stats.moved}</span> moved</p>
      <p class="text-sm"><span class="font-semibold tabular-nums">{c.stats.seconded}</span> seconded</p>
    </div>
    <div class="card col-span-2 p-4 sm:col-span-4 lg:col-span-6">
      <p class="label">With the majority</p>
      {#if pct === null}
        <p class="mt-1 text-sm text-slate-600 dark:text-slate-400">No yes or no votes in roll calls that weren't tied.</p>
      {:else}
        <div class="mt-1.5 flex items-center gap-3">
          <div class="h-2 flex-1 overflow-hidden rounded-full bg-slate-200 dark:bg-slate-800" aria-hidden="true">
            <div class="h-2 rounded-full bg-sky-500" style="width: {pct}%"></div>
          </div>
          <p class="shrink-0 text-sm"><span class="font-semibold tabular-nums">{c.stats.withMajority}</span> of {c.stats.majorityOf} ({pct}%)</p>
        </div>
        <p class="mt-1.5 text-xs text-slate-500 dark:text-slate-400">Yes or no votes on the side that got more yes-or-no votes. Tied roll calls and other votes (absent, abstained) aren't counted.</p>
      {/if}
    </div>
  </section>

  <section class="card mt-5">
    <h2 class="px-4 pt-4 text-base font-semibold">Voting record</h2>
    {#if c.votes.length === 0}
      <p class="px-4 pt-2 pb-5 text-sm text-slate-500 dark:text-slate-400">{filtered ? 'No roll calls match these filters.' : 'No roll call votes recorded yet.'}</p>
    {:else}
      <div class="mt-3 hidden grid-cols-[7rem_minmax(0,1fr)_6rem_6rem_5rem] gap-4 border-b border-slate-100 px-4 pb-2 text-xs font-medium tracking-wide text-slate-500 uppercase sm:grid dark:border-slate-800">
        <span>Date</span><span>Document</span><span>Vote</span><span>Result</span><span class="text-right">Yes–No</span>
      </div>
      <ul class="divide-y divide-slate-100 dark:divide-slate-800">
        {#each c.votes.slice(0, shown) as v, i (i)}
          <li class="grid grid-cols-[1fr_auto] gap-x-4 gap-y-1 px-4 py-3 text-sm sm:grid-cols-[7rem_minmax(0,1fr)_6rem_6rem_5rem] sm:items-baseline">
            <span class="text-slate-600 sm:order-none dark:text-slate-400">
              {#if v.meeting}<a href={v.meeting} class="text-inherit hover:text-sky-700 dark:hover:text-sky-400">{formatDate(v.date)}</a>{:else}{formatDate(v.date)}{/if}
            </span>
            <span class="col-span-2 row-start-2 min-w-0 sm:col-span-1 sm:row-start-auto">
              <a href="/documents/{encodeURIComponent(v.document)}" class="font-mono text-xs">{v.document}</a>
              <span class="ml-1 line-clamp-2 text-slate-800 sm:inline dark:text-slate-200">{v.title}</span>
              {#if v.question}<span class="mt-0.5 block text-xs text-slate-500 dark:text-slate-400">{v.question}</span>{/if}
            </span>
            <span class="row-start-1 col-start-2 text-right font-medium sm:col-start-auto sm:row-start-auto sm:text-left {valueTone[v.value] ?? 'text-slate-600 dark:text-slate-400'}">{v.valueRaw || valueLabel[v.value] || human(v.value)}</span>
            <span class="hidden text-slate-600 sm:inline dark:text-slate-400">{v.result ? human(v.result) : 'Not stated'}</span>
            <span class="hidden text-right text-slate-600 tabular-nums sm:inline dark:text-slate-400">{v.yes}–{v.no}</span>
            <span class="col-span-2 text-xs text-slate-500 sm:hidden dark:text-slate-400">{v.result ? human(v.result) : 'Result not stated'} · {v.yes}–{v.no}</span>
          </li>
        {/each}
      </ul>
      {#if c.votes.length > shown}
        <div class="border-t border-slate-100 p-3 text-center dark:border-slate-800">
          <button class="text-sm font-medium text-sky-700 hover:underline dark:text-sky-400" onclick={() => (shown += PAGE)}>Show {Math.min(PAGE, c.votes.length - shown)} more of {c.votes.length - shown}</button>
        </div>
      {/if}
    {/if}
  </section>
  <p class="mt-3 text-xs text-slate-500 dark:text-slate-400">Results are shown only where the source states them; civic doesn't work them out from the tally.</p>
{/if}
