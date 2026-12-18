<script>
  import { getJSON } from '../lib/api.js';
  import { formatDate, human } from '../lib/format.js';
  import { coverage, summary, joinRanges } from '../lib/coverage.svelte.js';
  import AlignmentGrid from '../lib/AlignmentGrid.svelte';
  import LocateMe from '../lib/LocateMe.svelte';
  import { seatOf, isCurrent } from '../lib/seat.js';
  import { council, current, councilName, many } from '../lib/council.svelte.js';
  import Avatar from '../lib/Avatar.svelte';
  import { districtBar } from '../lib/districts.js';

  let list = $state(null);
  let error = $state('');
  let myDistrict = $state('');

  let lseq = 0;
  $effect(() => {
    const c = council.slug;
    if (!council.ready) return;
    const mine = ++lseq;
    list = null;
    error = '';
    getJSON('/api/councilors', { council: c })
      .then((r) => mine === lseq && (list = r.councilors))
      .catch((e) => mine === lseq && (error = e.message));
  });

  // Metro's council districts are the "metro_district" boundary layer;
  // Portland's are "council_district".
  let districtLayer = $derived(current()?.kind === 'regional' ? 'metro_district' : 'council_district');

  let insights = $state(null);
  let insightsError = $state('');
  let split = $state(true);
  let since = $state('');
  let until = $state('');
  let seq = 0;
  $effect(() => {
    const f = { since, until, council: council.slug };
    if (!council.ready) return;
    const mine = ++seq;
    insights = null;
    getJSON('/api/insights', f)
      .then((r) => mine === seq && ((insights = r), (insightsError = '')))
      .catch((e) => mine === seq && (insightsError = e.message));
  });

  // Who was on the winning side most often when the council split.
  let winning = $derived(
    (insights?.members ?? [])
      .filter((m) => m.majorityOf >= 5)
      .map((m) => ({ ...m, pct: Math.round((100 * m.withMajority) / m.majorityOf) }))
      .sort((a, b) => b.pct - a.pct || b.majorityOf - a.majorityOf),
  );

  // Voting stats per member from the insights (same date range).
  let stats = $derived(new Map((insights?.members ?? []).map((m) => [m.slug, m])));
  const yesPct = (m) => (m && m.yes + m.no ? Math.round((100 * m.yes) / (m.yes + m.no)) : null);
  const square = (v) => (v === 'yes' ? 'bg-emerald-500' : v === 'no' ? 'bg-rose-500' : 'bg-slate-300 dark:bg-slate-600');

  // The first membership names the seat; others (committees) are listed by name.
  function seat(c) {
    const m = seatOf(c);
    if (!m) return '';
    const parts = [human(m.role)];
    if (m.district) parts.push(`District ${m.district}`);
    return parts.join(' · ');
  }

  function term(m) {
    if (!m?.start) return '';
    return m.end ? `${formatDate(m.start)} to ${formatDate(m.end)}` : `Since ${formatDate(m.start)}`;
  }

  // Group by district so members of one district sit together. Seats with
  // no district come last (such as Portland's mayor), or first when they are
  // all council presidents (Metro's president is elected region-wide).
  let groups = $derived.by(() => {
    if (!list) return [];
    const by = new Map();
    for (const c of list.filter(isCurrent)) {
      const d = seatOf(c)?.district || '';
      if (!by.has(d)) by.set(d, []);
      by.get(d).push(c);
    }
    const presidents = (by.get('') ?? []).every((c) => seatOf(c)?.role === 'president');
    const rank = (d) => (d === '' ? (presidents ? -1 : 1) : 0);
    return [...by.entries()]
      .sort(([a], [b]) => rank(a) - rank(b) || a.localeCompare(b, undefined, { numeric: true }))
      .map(([d, members]) => ({ district: d, members, label: d ? `District ${d}` : presidents ? 'President' : 'Other seats' }));
  });

  // People who have left the council, most recent first.
  let former = $derived(
    (list ?? []).filter((c) => !isCurrent(c)).sort((a, b) => (seatOf(b)?.end ?? '').localeCompare(seatOf(a)?.end ?? '')),
  );
</script>

<h1 class="text-2xl font-semibold tracking-tight">Councilors</h1>
<p class="mt-1 text-sm text-slate-600 dark:text-slate-400">
  {many() ? `${councilName()}: everyone` : 'Everyone'} in the roster, with the roll call votes recorded for them.
</p>

<LocateMe councilors={list ?? []} layer={districtLayer} bind:district={myDistrict} />

{#if error}
  <div class="mt-5 rounded-lg border border-rose-200 bg-rose-50 p-4 text-sm text-rose-800 dark:border-rose-900 dark:bg-rose-950/40 dark:text-rose-300">Couldn't load councilors: {error}</div>
{:else if !list}
  <div class="mt-5 grid animate-pulse gap-3 sm:grid-cols-2 lg:grid-cols-3">
    {#each Array(6) as _, i (i)}<div class="h-24 rounded-xl bg-slate-200 dark:bg-slate-800"></div>{/each}
  </div>
{:else if list.length === 0}
  <div class="card mt-5 p-10 text-center">
    <p class="font-medium">No councilors yet.</p>
    <p class="mt-2 text-sm text-slate-600 dark:text-slate-400">The roster is loaded the first time a crawl or fetch runs.</p>
  </div>
{:else}
  {#each groups as { district, members, label } (district)}
    <h2 class="label mt-6">
      {label}
      {#if district && district === myDistrict}<span class="ml-1.5 rounded-full bg-sky-100 px-2 py-0.5 text-sky-800 normal-case dark:bg-sky-900/60 dark:text-sky-200">Your district</span>{/if}
    </h2>
    <ul class="mt-2 grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
      {#each members as c (c.slug)}
        {@const st = stats.get(c.slug)}
        <li>
          <a href="/councilors/{c.slug}" class="card group relative block h-full overflow-hidden p-4 text-inherit hover:no-underline hover:ring-2 hover:ring-sky-500/40">
            <span class="absolute inset-x-0 top-0 h-1 {districtBar(seatOf(c)?.district)}"></span>
            <div class="flex items-center gap-3">
              <Avatar name={c.name} photo={c.photo} district={seatOf(c)?.district} size="lg" />
              <div class="min-w-0">
                <p class="font-semibold group-hover:text-sky-700 dark:group-hover:text-sky-400">{c.name}</p>
                <p class="mt-0.5 text-sm text-slate-600 dark:text-slate-400">{seat(c)}</p>
                <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">{term(seatOf(c))}</p>
              </div>
            </div>
            {#if st && st.rollCalls}
              <dl class="mt-3 grid grid-cols-3 gap-2 text-center">
                <div class="rounded-lg bg-slate-50 py-1.5 dark:bg-slate-800/60"><dt class="text-[10px] text-slate-500 uppercase dark:text-slate-400">Votes</dt><dd class="text-sm font-semibold tabular-nums">{st.rollCalls}</dd></div>
                <div class="rounded-lg bg-slate-50 py-1.5 dark:bg-slate-800/60"><dt class="text-[10px] text-slate-500 uppercase dark:text-slate-400">Yes</dt><dd class="text-sm font-semibold tabular-nums">{yesPct(st) ?? '—'}{yesPct(st) !== null ? '%' : ''}</dd></div>
                <div class="rounded-lg bg-slate-50 py-1.5 dark:bg-slate-800/60" title="Times they were the only yes or the only no"><dt class="text-[10px] text-slate-500 uppercase dark:text-slate-400">Alone</dt><dd class="text-sm font-semibold tabular-nums">{st.alone}</dd></div>
              </dl>
              {#if st.last?.length}
                <div class="mt-3 flex items-center gap-2">
                  <span class="text-[10px] text-slate-500 uppercase dark:text-slate-400">Latest</span>
                  <span class="flex gap-0.5" role="img" aria-label="Latest votes, newest first: {st.last.join(', ')}">
                    {#each st.last as v, i (i)}<span class="size-3 rounded-sm {square(v)}" title={v}></span>{/each}
                  </span>
                </div>
              {/if}
            {:else if c.votes}
              <p class="mt-3 text-xs text-slate-500 dark:text-slate-400">{c.votes} roll call {c.votes === 1 ? 'vote' : 'votes'}</p>
            {/if}
          </a>
        </li>
      {/each}
    </ul>
  {/each}
  {#if former.length}
    <h2 class="label mt-6">Former members</h2>
    <ul class="card mt-2 divide-y divide-slate-100 text-sm dark:divide-slate-800">
      {#each former as c (c.slug)}
        <li>
          <a href="/councilors/{c.slug}" class="flex flex-wrap items-baseline justify-between gap-x-4 px-4 py-2 text-inherit hover:bg-slate-50 hover:no-underline dark:hover:bg-slate-800/50">
            <span><span class="font-medium">{c.name}</span> <span class="text-slate-500 dark:text-slate-400">· {seat(c)}</span></span>
            <span class="text-xs text-slate-500 dark:text-slate-400">{term(seatOf(c))}{c.votes ? ` · ${c.votes} roll call ${c.votes === 1 ? 'vote' : 'votes'}` : ''}</span>
          </a>
        </li>
      {/each}
    </ul>
  {/if}
{/if}

{#if list?.length}
  <section class="card mt-8 p-4">
    <div class="flex flex-wrap items-end justify-between gap-3">
      <div>
        <h2 class="text-base font-semibold">Voting alignment</h2>
        <p class="mt-0.5 text-sm text-slate-600 dark:text-slate-400">How often each pair voted the same way, as a percentage of roll calls where both voted yes or no.</p>
      </div>
      <div class="flex flex-wrap items-end gap-2">
        <div class="inline-flex rounded-lg border border-slate-300 p-0.5 text-sm dark:border-slate-700" role="group" aria-label="Which roll calls">
          <button class="rounded-md px-2.5 py-1 {split ? 'bg-slate-900 text-white dark:bg-white dark:text-slate-900' : ''}" aria-pressed={split} onclick={() => (split = true)}>Split votes</button>
          <button class="rounded-md px-2.5 py-1 {split ? '' : 'bg-slate-900 text-white dark:bg-white dark:text-slate-900'}" aria-pressed={!split} onclick={() => (split = false)}>All votes</button>
        </div>
        <label class="w-36"><span class="sr-only">From</span><input class="input" type="date" bind:value={since} aria-label="From" /></label>
        <label class="w-36"><span class="sr-only">To</span><input class="input" type="date" bind:value={until} aria-label="To" /></label>
      </div>
    </div>
    {#if insightsError}
      <p class="mt-4 text-sm text-rose-700 dark:text-rose-400">Couldn't load voting alignment: {insightsError}</p>
    {:else if !insights}
      <div class="mt-4 h-64 animate-pulse rounded-lg bg-slate-100 dark:bg-slate-800"></div>
    {:else if insights.rollCalls === 0}
      <p class="mt-4 text-sm text-slate-500 dark:text-slate-400">No roll calls in this range.</p>
    {:else}
      <p class="mt-3 text-xs text-slate-500 dark:text-slate-400">
        {insights.splitRollCalls} of {insights.rollCalls} roll calls were split (at least one yes and one no).
        {split ? 'Unanimous votes are left out, since everyone agrees on them.' : 'Most votes are unanimous, so most pairs score high here.'}
        {#if summary(coverage.data)}{summary(coverage.data)}{coverage.data.gaps.length ? `, except ${joinRanges(coverage.data.gaps)}` : ''}.{/if}
      </p>
      <div class="mt-3 grid gap-6 xl:grid-cols-[minmax(0,1fr)_18rem]">
        <AlignmentGrid data={insights} {split} />
        <div>
          <h3 class="label">On the winning side of split votes</h3>
          {#if winning.length === 0}
            <p class="mt-2 text-sm text-slate-500 dark:text-slate-400">No split roll calls that weren't tied.</p>
          {:else}
            <ul class="mt-2 space-y-1.5 text-sm">
              {#each winning as m (m.slug)}
                <li class="grid grid-cols-[8rem_minmax(0,1fr)_4.5rem] items-center gap-2">
                  <a href="/councilors/{m.slug}" class="truncate text-inherit">{m.name}</a>
                  <div class="h-2 overflow-hidden rounded-full bg-slate-200 dark:bg-slate-800" aria-hidden="true"><div class="h-2 rounded-full bg-sky-500" style="width: {m.pct}%"></div></div>
                  <span class="text-right text-slate-600 tabular-nums dark:text-slate-400" title="{m.withMajority} of {m.majorityOf} split roll calls">{m.pct}% <span class="text-xs">of {m.majorityOf}</span></span>
                </li>
              {/each}
            </ul>
            <p class="mt-2 text-xs text-slate-500 dark:text-slate-400">Members who are usually on the winning side when the council splits are often the deciding votes. Tied roll calls aren't counted, nor anyone with fewer than 5 such votes.</p>
          {/if}
        </div>
      </div>
    {/if}
  </section>
{/if}
