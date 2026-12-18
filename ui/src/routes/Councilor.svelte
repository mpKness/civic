<script>
  import { untrack } from 'svelte';
  import { getJSON } from '../lib/api.js';
  import { route, navigate } from '../lib/router.svelte.js';
  import { formatDate, human } from '../lib/format.js';
  import { coverage, summary, joinRanges } from '../lib/coverage.svelte.js';
  import { seatOf } from '../lib/seat.js';
  import Avatar from '../lib/Avatar.svelte';
  import TopicTag from '../lib/TopicTag.svelte';
  import { topicBar } from '../lib/topics.js';
  import { districtBar } from '../lib/districts.js';
  import { shortDate } from '../lib/outcome.js';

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

  let insights = $state(null);
  let iseq = 0;
  // Compare with the councilor's own council only (civic may follow several).
  async function loadInsights(f, council) {
    const mine = ++iseq;
    try {
      const res = await getJSON('/api/insights', { since: f.since, until: f.until, council });
      if (mine === iseq) insights = res;
    } catch {
      if (mine === iseq) insights = null;
    }
  }

  async function load(f) {
    const mine = ++seq;
    loading = true;
    try {
      const res = await getJSON('/api/councilors/' + encodeURIComponent(slug), f);
      if (mine !== seq) return;
      loadInsights(f, res.memberships[0]?.bodySlug ?? '');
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

  let seat = $derived(seatOf(c));

  const pctOf = (a, b) => (b ? Math.round((100 * a) / b) : null);

  // This councilor's row of the alignment grid, on split votes.
  let me = $derived(insights?.members.findIndex((m) => m.slug === slug) ?? -1);
  let alike = $derived(
    me < 0
      ? []
      : insights.members
          .map((m, i) => ({ ...m, cell: insights.alignment.split[me][i] }))
          .filter((m) => m.slug !== slug && m.cell[1] >= 5)
          .map((m) => ({ ...m, pct: pctOf(...m.cell) }))
          .sort((a, b) => b.pct - a.pct || b.cell[1] - a.cell[1]),
  );

  // Everyone who shares this councilor's district, this councilor first.
  let district = $derived(seat?.district);
  let colleagues = $derived(
    me < 0 || !district
      ? []
      : insights.members
          .map((m, i) => ({ ...m, cell: insights.alignment.split[me][i] }))
          .filter((m) => m.district === district)
          .sort((a, b) => (b.slug === slug) - (a.slug === slug)),
  );

  // Ordinances and resolutions are voted on; presentations and reports are
  // usually placed on file, so their outcomes are counted apart.
  const isLegislation = (d) => /ordinance|resolution/.test(d.docType ?? '');
  let sponsoredCounts = $derived.by(() => {
    const out = { lead: 0, co: 0, legislation: 0, passed: 0, amended: 0, failed: 0, pending: 0, items: 0, onFile: 0 };
    for (const d of c?.sponsored ?? []) {
      d.lead ? out.lead++ : out.co++;
      if (!isLegislation(d)) {
        out.items++;
        if (d.status === 'placed_on_file') out.onFile++;
        continue;
      }
      out.legislation++;
      if (d.amended) out.amended++;
      if (d.status === 'passed') out.passed++;
      else if (d.status === 'failed') out.failed++;
      else if (!d.status || d.status === 'pending') out.pending++;
    }
    return out;
  });
  let sponsoredShown = $state(10);
  const statusTone = {
    passed: 'bg-emerald-100 text-emerald-800 dark:bg-emerald-950 dark:text-emerald-300',
    failed: 'bg-rose-100 text-rose-800 dark:bg-rose-950 dark:text-rose-300',
  };
  // Where they stood apart: the only yes or no, or on the losing side of a
  // split vote. Newest first, from the votes already loaded.
  let apart = $derived((c?.votes ?? []).filter((v) => v.alone || v.withMajority === false));
  // What they bring forward, by topic.
  let byTopic = $derived.by(() => {
    const m = new Map();
    for (const d of c?.sponsored ?? []) {
      if (!d.topic) continue;
      const e = m.get(d.topic.key) ?? { topic: d.topic, n: 0 };
      e.n++;
      m.set(d.topic.key, e);
    }
    return [...m.values()].sort((a, b) => b.n - a.n);
  });
  let topicMax = $derived(Math.max(1, ...byTopic.map((t) => t.n)));
  let photoByslug = $derived(new Map((insights?.members ?? []).map((m) => [m.slug, m.photo])));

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
  <header class="card relative mt-4 overflow-hidden p-5">
    <span class="absolute inset-x-0 top-0 h-1.5 {districtBar(seat?.district)}"></span>
    <div class="flex flex-wrap items-center gap-5">
      <div class="text-center">
        <Avatar name={c.name} photo={c.photo} district={seat?.district} size="xl" />
        {#if c.photo && c.photoCredit?.credit}
          <p class="mt-1 text-[10px] text-slate-500 dark:text-slate-400">Photo: {#if c.photoCredit.page}<a href={c.photoCredit.page} target="_blank" rel="noopener">{c.photoCredit.credit}</a>{:else}{c.photoCredit.credit}{/if}</p>
        {/if}
      </div>
      <div class="min-w-0 flex-1">
        <h1 class="text-2xl font-semibold tracking-tight">{c.name}</h1>
        {#if seat}
          <p class="mt-1 text-slate-600 dark:text-slate-400">
            {human(seat.role)}{seat.district ? `, District ${seat.district}` : ''} · {seat.body}
            <span class="text-slate-500">· {seat.end ? `${formatDate(seat.start)} to ${formatDate(seat.end)}` : `since ${formatDate(seat.start)}`}</span>
          </p>
        {/if}
        {#each c.memberships.filter((m) => m !== seat) as m, i (i)}
          <p class="text-sm text-slate-500 dark:text-slate-400">
            {human(m.role)}{m.district ? `, District ${m.district}` : ''} · {m.body}{m.end ? ` · ${formatDate(m.start)} to ${formatDate(m.end)}` : ''}
          </p>
        {/each}
      </div>
      {#if colleagues.length > 1}
        <div>
          <p class="label">District {district} colleagues</p>
          <ul class="mt-1.5 flex gap-1.5">
            {#each colleagues.filter((m) => m.slug !== slug) as m (m.slug)}
              <li><a href="/councilors/{m.slug}" title={m.name} class="hover:no-underline"><Avatar name={m.name} photo={photoByslug.get(m.slug)} district={district} size="sm" /></a></li>
            {/each}
          </ul>
        </div>
      {/if}
    </div>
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

  {#if insights && me >= 0}
    <div class="mt-5 grid gap-5 lg:grid-cols-2">
      <section class="card min-w-0 p-4">
        <h2 class="text-base font-semibold">Votes most alike</h2>
        <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">How often each colleague voted the same way as {c.name} in split roll calls (at least one yes and one no) where both voted yes or no. Colleagues with fewer than 5 such votes are left out.</p>
        {#if alike.length === 0}
          <p class="mt-3 text-sm text-slate-500 dark:text-slate-400">No split roll calls in this range.</p>
        {:else}
          <ul class="mt-3 space-y-1.5 text-sm">
            {#each alike as m (m.slug)}
              <li class="grid grid-cols-[9rem_minmax(0,1fr)_5.5rem] items-center gap-2">
                <a href="/councilors/{m.slug}" class="truncate text-inherit">{m.name}</a>
                <div class="h-2 overflow-hidden rounded-full bg-slate-200 dark:bg-slate-800" aria-hidden="true"><div class="h-2 rounded-full bg-sky-500" style="width: {m.pct}%"></div></div>
                <span class="text-right text-slate-600 tabular-nums dark:text-slate-400" title="Same vote in {m.cell[0]} of {m.cell[1]} split roll calls">{m.pct}% <span class="text-xs">of {m.cell[1]}</span></span>
              </li>
            {/each}
          </ul>
          <p class="mt-3 text-xs text-slate-500 dark:text-slate-400"><a href={'/councilors' + (seat?.bodySlug ? '?council=' + encodeURIComponent(seat.bodySlug) : '')}>See the whole council's grid</a>.</p>
        {/if}
      </section>

      {#if colleagues.length > 1}
        <section class="card min-w-0 p-4">
          <h2 class="text-base font-semibold">District {district}</h2>
          <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
            The councilors elected from District {district}, side by side. <a href={'/documents?area=' + encodeURIComponent((seat?.bodySlug === 'metro-council' ? 'metro_district:' : 'council_district:') + district)}>Documents about District {district}</a>
          </p>
          <div class="mt-3 overflow-x-auto">
            <table class="w-full text-sm tabular-nums">
              <thead class="text-left text-xs text-slate-500 dark:text-slate-400">
                <tr class="border-b border-slate-100 dark:border-slate-800">
                  <th class="py-1.5 pr-2 font-medium"></th>
                  <th class="px-2 py-1.5 text-right font-medium" title="Roll calls with a recorded vote">Roll calls</th>
                  <th class="px-2 py-1.5 text-right font-medium" title="Absent, abstained, excused or recused">Missed</th>
                  <th class="px-2 py-1.5 text-right font-medium" title="On the winning side of split roll calls that weren't tied">Winning side</th>
                  <th class="px-2 py-1.5 text-right font-medium" title="Documents introduced, alone or with others; how many passed">Introduced</th>
                  <th class="py-1.5 pl-2 text-right font-medium" title="Same vote as {c.name} in split roll calls">Agrees</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-slate-100 dark:divide-slate-800">
                {#each colleagues as m (m.slug)}
                  {@const sp = m.sponsorship}
                  <tr class={m.slug === slug ? 'font-semibold' : ''}>
                    <td class="py-1.5 pr-2">{#if m.slug === slug}{m.name}{:else}<a href="/councilors/{m.slug}" class="text-inherit">{m.name}</a>{/if}</td>
                    <td class="px-2 py-1.5 text-right">{m.rollCalls}</td>
                    <td class="px-2 py-1.5 text-right">{m.other}{#if m.rollCalls}<span class="ml-1 text-xs font-normal text-slate-500">({pctOf(m.other, m.rollCalls)}%)</span>{/if}</td>
                    <td class="px-2 py-1.5 text-right">{m.majorityOf ? `${pctOf(m.withMajority, m.majorityOf)}%` : '–'}</td>
                    <td class="px-2 py-1.5 text-right">{sp.lead + sp.co}{#if sp.lead + sp.co}<span class="ml-1 text-xs font-normal text-slate-500">({sp.passed} passed)</span>{/if}</td>
                    <td class="py-1.5 pl-2 text-right">{m.slug === slug ? '' : m.cell[1] ? `${pctOf(...m.cell)}%` : '–'}</td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        </section>
      {/if}
    </div>
  {/if}

  {#if apart.length || byTopic.length}
    <div class="mt-5 grid gap-5 lg:grid-cols-2">
      <section class="card min-w-0 p-4">
        <h2 class="text-base font-semibold">Where {c.name.split(' ').at(-1)} stood apart</h2>
        <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">The only yes or the only no, or on the losing side of a split vote.</p>
        {#if apart.length === 0}
          <p class="mt-3 text-sm text-slate-500 dark:text-slate-400">Always with the majority in this range.</p>
        {:else}
          <ul class="mt-3 space-y-2.5 text-sm">
            {#each apart.slice(0, 6) as v, i (i)}
              <li class="flex gap-3">
                <span class="w-14 shrink-0 text-xs text-slate-500 dark:text-slate-400">{shortDate(v.date)}</span>
                <span class="min-w-0 flex-1">
                  <a href="/documents/{encodeURIComponent(v.document)}" class="line-clamp-1 text-slate-800 dark:text-slate-200">{v.title}</a>
                  <span class="text-xs text-slate-500 dark:text-slate-400">
                    Voted <span class="font-medium {valueTone[v.value] ?? ''}">{valueLabel[v.value] ?? v.value}</span>, {v.yes}–{v.no}{v.alone ? ' · the only one' : ' · on the losing side'}{v.amendment ? ' · amendment' : ''}
                  </span>
                </span>
              </li>
            {/each}
          </ul>
          {#if apart.length > 6}<p class="mt-2 text-xs text-slate-500 dark:text-slate-400">{apart.length - 6} more in the voting record below.</p>{/if}
        {/if}
      </section>
      {#if byTopic.length}
        <section class="card min-w-0 p-4">
          <h2 class="text-base font-semibold">What they bring forward</h2>
          <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">Documents they introduced, by topic.</p>
          <ul class="mt-3 space-y-1.5 text-sm">
            {#each byTopic as t (t.topic.key)}
              <li class="grid grid-cols-[8.5rem_minmax(0,1fr)_2rem] items-center gap-2">
                <a href="/documents?topic={t.topic.key}" class="truncate text-inherit">{t.topic.label}</a>
                <div class="h-2.5 overflow-hidden rounded-full bg-slate-100 dark:bg-slate-800" aria-hidden="true"><div class="h-2.5 rounded-full {topicBar[t.topic.key] ?? 'bg-slate-400'}" style="width: {(100 * t.n) / topicMax}%"></div></div>
                <span class="text-right tabular-nums">{t.n}</span>
              </li>
            {/each}
          </ul>
        </section>
      {/if}
    </div>
  {/if}

  <section class="card mt-5 p-4">
    <h2 class="text-base font-semibold">Introduced</h2>
    {#if c.sponsored.length === 0}
      <p class="mt-1 text-sm text-slate-500 dark:text-slate-400">{filtered ? 'Nothing matches these filters.' : `No documents name ${c.name} under "Introduced by" yet.`}</p>
    {:else}
      {@const sc = sponsoredCounts}
      <div class="mt-3 grid grid-cols-2 gap-3 sm:grid-cols-4">
        <div><p class="label">Documents</p><p class="mt-0.5 text-xl font-semibold tabular-nums">{c.sponsored.length}</p><p class="text-xs text-slate-500 dark:text-slate-400">{sc.lead} lead, {sc.co} co-sponsored</p></div>
        <div><p class="label">Ordinances and resolutions</p><p class="mt-0.5 text-xl font-semibold tabular-nums">{sc.legislation}</p><p class="text-xs text-slate-500 dark:text-slate-400">{sc.amended} amended by the council</p></div>
        <div>
          <p class="label">Of those, passed</p>
          <p class="mt-0.5 text-xl font-semibold tabular-nums text-emerald-700 dark:text-emerald-400">{sc.passed}</p>
          <p class="text-xs text-slate-500 dark:text-slate-400">{sc.failed} failed, {sc.pending} pending{sc.legislation - sc.passed - sc.failed - sc.pending ? `, ${sc.legislation - sc.passed - sc.failed - sc.pending} other` : ''}</p>
        </div>
        <div><p class="label">Other items</p><p class="mt-0.5 text-xl font-semibold tabular-nums">{sc.items}</p><p class="text-xs text-slate-500 dark:text-slate-400">Presentations, reports, hearings; {sc.onFile} placed on file</p></div>
      </div>
      <ul class="mt-3 divide-y divide-slate-100 dark:divide-slate-800">
        {#each c.sponsored.slice(0, sponsoredShown) as d (d.document)}
          <li class="grid grid-cols-[1fr_auto] gap-x-3 gap-y-0.5 py-2.5 text-sm">
            <span class="min-w-0">
              <a href="/documents/{encodeURIComponent(d.document)}" class="font-mono text-xs">{d.document}</a>
              <span class="ml-1 text-slate-800 dark:text-slate-200">{d.title}</span>
              {#if d.topic}<span class="ml-1"><TopicTag topic={d.topic} /></span>{/if}
            </span>
            <span class="flex items-start justify-end gap-1.5 text-xs whitespace-nowrap">
              {#if d.amended}<span class="rounded-full bg-amber-100 px-2 py-0.5 text-amber-800 dark:bg-amber-950 dark:text-amber-300">Amended</span>{/if}
              <span class="rounded-full px-2 py-0.5 {statusTone[d.status] ?? 'bg-slate-100 text-slate-700 dark:bg-slate-800 dark:text-slate-300'}">{d.statusRaw || human(d.status) || 'Pending'}</span>
            </span>
            <span class="col-span-2 text-xs text-slate-500 dark:text-slate-400">
              {[human(d.docType), d.lead ? 'Lead sponsor' : 'Co-sponsor', d.firstHeard ? `first heard ${formatDate(d.firstHeard)}` : ''].filter(Boolean).join(' · ')}{#if d.with.length}{' · with '}{#each d.with as w, i (i)}{i ? ', ' : ''}{#if w.slug}<a href="/councilors/{w.slug}">{w.name}</a>{:else}{w.name}{/if}{/each}{/if}
            </span>
          </li>
        {/each}
      </ul>
      {#if c.sponsored.length > sponsoredShown}
        <button class="mt-2 text-sm font-medium text-sky-700 hover:underline dark:text-sky-400" onclick={() => (sponsoredShown = c.sponsored.length)}>Show all {c.sponsored.length}</button>
      {/if}
      <p class="mt-2 text-xs text-slate-500 dark:text-slate-400">From each document's "Introduced by" line, matched to the roster by full name. Dates are when the document was first heard.</p>
    {/if}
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
              {#if v.topic || v.alone || v.withMajority === false}
                <span class="mt-1 flex flex-wrap gap-1.5">
                  <TopicTag topic={v.topic} />
                  {#if v.alone}<span class="rounded-md bg-rose-100 px-1.5 py-0.5 text-[11px] leading-4 font-semibold text-rose-800 dark:bg-rose-500/15 dark:text-rose-300">The only {v.value}</span>
                  {:else if v.withMajority === false}<span class="rounded-md bg-amber-100 px-1.5 py-0.5 text-[11px] leading-4 font-semibold text-amber-900 dark:bg-amber-500/15 dark:text-amber-300">Losing side</span>{/if}
                </span>
              {/if}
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
