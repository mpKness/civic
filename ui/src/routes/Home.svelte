<script>
  // The home page: what the selected council did in one week, at a glance.
  import { getJSON } from '../lib/api.js';
  import { route, navigate } from '../lib/router.svelte.js';
  import { formatDate, formatClock, formatWeekday } from '../lib/format.js';
  import { council, scope, councilName, current } from '../lib/council.svelte.js';
  import { score, shortDate } from '../lib/outcome.js';
  import { myDistrict } from '../lib/myarea.svelte.js';
  import { seatOf, isCurrent } from '../lib/seat.js';
  import { topicBar } from '../lib/topics.js';
  import TopicTag from '../lib/TopicTag.svelte';
  import OutcomePill from '../lib/OutcomePill.svelte';
  import VoteBar from '../lib/VoteBar.svelte';
  import Avatar from '../lib/Avatar.svelte';
  import PersonName from '../lib/PersonName.svelte';
  import { follows, checkAll, hrefOf, unfollow } from '../lib/follows.svelte.js';

  let week = $state(null);
  let error = $state('');
  let loading = $state(true);
  let fellBack = $state(false); // showing last week because this week has nothing yet
  let councilors = $state([]);
  let seq = 0;

  let start = $derived(route.query.get('week') ?? '');

  // Followed searches: count what's new since each was last opened.
  $effect(() => {
    if (follows.list.length) checkAll();
  });
  let search = $state('');
  function goSearch(e) {
    e.preventDefault();
    if (search.trim()) navigate('/documents?q=' + encodeURIComponent(search.trim()));
  }
  let layer = $derived(current()?.kind === 'regional' ? 'metro_district' : 'council_district');
  let district = $derived(myDistrict(layer));
  let mine = $derived(district ? councilors.filter((c) => isCurrent(c) && seatOf(c)?.district === district) : []);

  $effect(() => {
    const c = scope(false);
    const s = start;
    if (!council.ready) return;
    const mine = ++seq;
    loading = true;
    error = '';
    getJSON('/api/week', { council: c, start: s })
      .then(async (w) => {
        // Early in the week there may be nothing yet: show last week instead.
        if (!s && w.decisions.length === 0 && w.meetings.every((m) => m.date > w.today)) {
          const prev = await getJSON('/api/week', { council: c, start: w.previous });
          if (prev.decisions.length) {
            prev.next = w.next;
            if (mine === seq) {
              week = prev;
              fellBack = true;
            }
            return;
          }
        }
        if (mine === seq) {
          week = w;
          fellBack = false;
        }
      })
      .catch((e) => mine === seq && (error = e.message))
      .finally(() => mine === seq && (loading = false));
    getJSON('/api/councilors', { council: c })
      .then((r) => (councilors = r.councilors))
      .catch(() => {});
  });

  let isThisWeek = $derived(week && week.since <= week.today && week.today <= week.until);
  let range = $derived(week ? weekRange(week.since, week.until) : '');
  function weekRange(a, b) {
    const fa = formatDate(a), fb = formatDate(b);
    const [ma, da] = fa.split(' ');
    const [mb, db] = fb.split(' ');
    const d1 = da.replace(',', ''), d2 = db.replace(',', '');
    return ma === mb ? `${ma} ${d1}–${d2}` : `${ma} ${d1} – ${mb} ${d2}`;
  }

  let councilMeetings = $derived(week ? week.meetings.filter((m) => !m.body.toLowerCase().includes('committee')).length : 0);
  let decided = $derived(week ? week.decisions.filter((d) => d.outcome !== 'heard') : []);
  let heard = $derived(week ? week.decisions.filter((d) => d.outcome === 'heard') : []);
  let showAll = $state(false);
  let shown = $derived(showAll ? decided : decided.slice(0, 8));
  let topicMax = $derived(week?.topics.length ? Math.max(...week.topics.map((t) => t.count)) : 1);
  let close = $derived(week?.closeVotes?.[0] ?? null);

  const outcomeLabel = (d) => {
    const sc = score(d.tally);
    if (d.outcome === 'passed' || d.outcome === 'failed') return sc ? `${d.label} ${sc}` : d.label;
    return d.label;
  };

  function goWeek(s) {
    navigate(s ? `/?week=${s}` : '/');
  }
</script>

<section class="flex flex-wrap items-end justify-between gap-4">
  <div>
    <p class="text-xs font-semibold tracking-wide text-sky-700 uppercase dark:text-sky-400">
      {councilName()}{#if week} · {isThisWeek ? 'This week' : fellBack ? 'Last week' : 'Week of'} {range}{/if}
    </p>
    <h1 class="mt-1 text-3xl font-extrabold tracking-tight sm:text-4xl">
      {#if !week || isThisWeek}What the council did this week{:else if fellBack}What the council did last week{:else}What the council did that week{/if}
    </h1>
    <p class="mt-1.5 max-w-2xl text-slate-600 dark:text-slate-400">The decisions, the close calls, and what's coming up next.</p>
  </div>
  {#if week}
    <nav class="flex gap-1.5" aria-label="Weeks">
      <button class="btn" onclick={() => goWeek(week.previous)}>‹ Earlier week</button>
      {#if week.following}
        <button class="btn" onclick={() => goWeek(week.following)}>Later week ›</button>
      {/if}
      {#if start}
        <button class="btn" onclick={() => goWeek('')}>This week</button>
      {/if}
    </nav>
  {/if}
</section>

{#if error}
  <div class="mt-6 rounded-lg border border-rose-200 bg-rose-50 p-4 text-sm text-rose-800 dark:border-rose-900 dark:bg-rose-950/40 dark:text-rose-300">Couldn't load this week: {error}</div>
{:else if !week}
  <div class="mt-6 grid gap-3 sm:grid-cols-4">
    {#each [1, 2, 3, 4] as i (i)}<div class="h-24 animate-pulse rounded-xl bg-slate-200 dark:bg-slate-800"></div>{/each}
  </div>
{:else}
  <section class="mt-6 grid grid-cols-2 gap-3 lg:grid-cols-4" aria-busy={loading}>
    <div class="card p-4">
      <p class="label">Meetings</p>
      <p class="mt-1 text-3xl font-extrabold">{week.meetings.length}</p>
      <p class="text-xs text-slate-500 dark:text-slate-400">
        {councilMeetings} council, {week.meetings.length - councilMeetings} committee
      </p>
    </div>
    <div class="card p-4">
      <p class="label">Decisions</p>
      <p class="mt-1 text-3xl font-extrabold text-emerald-700 dark:text-emerald-400">{week.counts.passed ?? 0} <span class="text-sm font-semibold">passed</span></p>
      <p class="text-xs text-slate-500 dark:text-slate-400">{[['failed', 'failed'], ['delayed', 'continued'], ['advanced', 'to 2nd reading'], ['referred', 'referred']].filter(([k]) => week.counts[k]).map(([k, w]) => `${week.counts[k]} ${w}`).join(' · ') || 'Nothing failed or delayed'}</p>
    </div>
    <div class="card p-4 {week.closeVotes.length ? 'border-rose-300 dark:border-rose-900' : ''}">
      <p class="label {week.closeVotes.length ? 'text-rose-700 dark:text-rose-400' : ''}">Close votes</p>
      <p class="mt-1 text-3xl font-extrabold">{week.closeVotes.length}</p>
      <p class="text-xs text-slate-500 dark:text-slate-400">Split votes decided by 2 or fewer</p>
    </div>
    <div class="card p-4">
      <p class="label">New proposals</p>
      <p class="mt-1 text-3xl font-extrabold">{week.new}</p>
      <p class="text-xs text-slate-500 dark:text-slate-400">Heard for the first time</p>
    </div>
  </section>

  <div class="mt-6 flex flex-wrap items-start gap-6">
    <div class="flex min-w-0 flex-[999_1_560px] flex-col gap-6">
      <section class="card p-5" aria-labelledby="decided">
        <div class="flex items-baseline justify-between gap-3">
          <h2 id="decided" class="text-lg font-bold">Decided</h2>
          <a href="/documents?since={week.since}&until={week.until}" class="text-sm font-medium">All documents this week →</a>
        </div>
        {#if decided.length === 0}
          <p class="mt-3 text-sm text-slate-600 dark:text-slate-400">
            No decisions recorded {isThisWeek ? 'yet this week' : 'this week'}.{#if heard.length} {heard.length} {heard.length === 1 ? 'item was' : 'items were'} heard without a decision.{/if}
          </p>
        {:else}
          <ul class="mt-2 divide-y divide-slate-100 dark:divide-slate-800">
            {#each shown as d, i (d.document + d.date + i)}
              <li class="grid grid-cols-1 gap-2 py-3 sm:grid-cols-[8.5rem_minmax(0,1fr)_9rem] sm:items-center sm:gap-4">
                <div><OutcomePill key={d.outcome} label={outcomeLabel(d)} title={d.actionRaw} /></div>
                <div class="min-w-0">
                  <a href="/documents/{encodeURIComponent(d.document)}" class="font-semibold text-slate-800 hover:text-sky-700 dark:text-slate-200 dark:hover:text-sky-400">
                    {#if d.emergency}<span class="mr-1.5 rounded bg-amber-100 px-1.5 py-0.5 align-[1px] text-[11px] font-semibold text-amber-900 dark:bg-amber-500/15 dark:text-amber-300">Emergency</span>{/if}{d.shortTitle || d.title}
                  </a>
                  <p class="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-slate-500 dark:text-slate-400">
                    <TopicTag topic={d.topic} />
                    <span class="font-mono">{d.document}</span>
                    {#if d.meeting}<a href={d.meeting} class="text-slate-500 dark:text-slate-400">{d.body} · {shortDate(d.date)}</a>{:else}<span>{d.body} · {shortDate(d.date)}</span>{/if}
                  </p>
                </div>
                <VoteBar tally={d.tally} />
              </li>
            {/each}
          </ul>
          {#if decided.length > shown.length}
            <button class="mt-2 text-sm font-medium text-sky-700 hover:underline dark:text-sky-400" onclick={() => (showAll = true)}>Show all {decided.length} decisions</button>
          {/if}
          {#if heard.length}
            <p class="mt-3 text-xs text-slate-500 dark:text-slate-400">
              Also heard without a decision: {heard.length} {heard.length === 1 ? 'item' : 'items'} (presentations, reports and first readings).
            </p>
          {/if}
        {/if}
      </section>

      {#if close}
        <section class="card border-rose-200 bg-rose-50/40 p-5 dark:border-rose-900/60 dark:bg-rose-950/20" aria-labelledby="close-call">
          <div class="flex flex-wrap items-baseline justify-between gap-2">
            <h2 id="close-call" class="text-lg font-bold">Close call</h2>
            <span class="text-sm font-semibold {close.yes.length > close.no.length ? 'text-emerald-700 dark:text-emerald-400' : 'text-rose-700 dark:text-rose-400'}">
              {close.yes.length} yes, {close.no.length} no{close.result ? ` · ${close.result === 'passed' ? 'passed' : close.result === 'failed' ? 'failed' : close.result}` : ''}
            </span>
          </div>
          <p class="mt-2 font-semibold">{close.amendment ? `Amendment “${close.amendment}”` : close.question || 'Vote'}</p>
          <p class="mt-0.5 text-sm text-slate-600 dark:text-slate-400">
            On <a href="/documents/{encodeURIComponent(close.document)}">{close.title}</a> · {#if close.meeting}<a href={close.meeting}>{close.body}, {shortDate(close.date)}</a>{:else}{close.body}, {shortDate(close.date)}{/if}
          </p>
          <div class="mt-3 grid gap-4 sm:grid-cols-2">
            <div>
              <p class="text-sm font-bold text-emerald-700 dark:text-emerald-400">Yes ({close.yes.length})</p>
              <p class="mt-1 text-sm">{#each close.yes as n, i (i)}{i ? ', ' : ''}<PersonName {n} />{/each}</p>
            </div>
            <div>
              <p class="text-sm font-bold text-rose-700 dark:text-rose-400">No ({close.no.length})</p>
              <p class="mt-1 text-sm">{#each close.no as n, i (i)}{i ? ', ' : ''}<PersonName {n} />{/each}</p>
            </div>
          </div>
          {#if week.closeVotes.length > 1}
            <p class="mt-3 text-xs text-slate-500 dark:text-slate-400">
              {week.closeVotes.length - 1} more close {week.closeVotes.length === 2 ? 'vote' : 'votes'} this week:
              {#each week.closeVotes.slice(1, 4) as c, i (i)}{i ? '; ' : ''}<a href="/documents/{encodeURIComponent(c.document)}">{c.amendment || c.title}</a> ({c.yes.length}–{c.no.length}){/each}
            </p>
          {/if}
        </section>
      {/if}

      {#if week.newItems.length}
        <section class="card p-5" aria-labelledby="new-items">
          <h2 id="new-items" class="text-lg font-bold">New this week</h2>
          <ul class="mt-2 space-y-2">
            {#each week.newItems.slice(0, 6) as d, i (d.document + i)}
              <li class="grid grid-cols-[6.5rem_minmax(0,1fr)] items-baseline gap-x-3">
                <span><TopicTag topic={d.topic} /></span>
                <span class="min-w-0">
                  <a href="/documents/{encodeURIComponent(d.document)}" class="text-sm font-medium text-slate-800 hover:text-sky-700 dark:text-slate-200 dark:hover:text-sky-400">{d.shortTitle || d.title}</a>
                  <span class="block text-xs text-slate-500 dark:text-slate-400">{d.body}, {shortDate(d.date)}</span>
                </span>
              </li>
            {/each}
          </ul>
        </section>
      {/if}
    </div>

    <aside class="flex min-w-0 flex-[1_1_320px] flex-col gap-6">
      <section class="card p-5" aria-labelledby="following">
        <h2 id="following" class="label">{follows.list.length ? 'Following' : 'Follow what you care about'}</h2>
        <form class="mt-2" role="search" onsubmit={goSearch}>
          <label>
            <span class="sr-only">Search every document</span>
            <input class="input" type="search" placeholder="A street, a park, a subject…" bind:value={search} />
          </label>
        </form>
        {#if follows.list.length}
          <ul class="mt-3 divide-y divide-slate-100 dark:divide-slate-800">
            {#each follows.list as f (f.key)}
              {@const c = follows.counts[f.key]}
              <li class="flex items-center gap-2 py-2">
                <a href={hrefOf(f)} class="min-w-0 flex-1 truncate text-sm font-medium text-slate-800 dark:text-slate-200" title={f.label}>{f.label}</a>
                {#if c?.count}
                  <a href={hrefOf(f)} class="shrink-0 rounded-full bg-sky-600 px-2 py-0.5 text-xs font-semibold text-white hover:no-underline">{c.count} new</a>
                {/if}
                <button class="shrink-0 rounded px-1 text-slate-400 hover:text-rose-600" title="Stop following" aria-label="Stop following {f.label}" onclick={() => unfollow(f.key)}>×</button>
              </li>
            {/each}
          </ul>
          <p class="mt-1 text-xs text-slate-500 dark:text-slate-400">Saved in this browser only.</p>
        {:else}
          <p class="mt-2 text-sm text-slate-600 dark:text-slate-400">Search every word of every document, then press <span class="font-semibold">Follow this search</span> to see new matches here. No account needed.</p>
        {/if}
      </section>
      {#if week.next}
        {@const n = week.next}
        <section class="card p-5" aria-labelledby="coming-up">
          <p class="text-xs font-semibold tracking-wide text-sky-700 uppercase dark:text-sky-400">
            Coming up · {n.date === week.today ? 'Today' : `${n.startsAt ? formatWeekday(n.startsAt) + ', ' : ''}${shortDate(n.date)}`}{n.startsAt ? `, ${formatClock(n.startsAt)}` : ''}
          </p>
          <h2 id="coming-up" class="mt-1 text-lg font-bold"><a href={n.path} class="text-inherit">{n.body}</a></h2>
          <p class="text-xs text-slate-500 dark:text-slate-400">
            {n.agendaItems ? `${n.agendaItems} agenda items · agenda published` : `${n.items} ${n.items === 1 ? 'document' : 'documents'} scheduled so far · agenda not out yet`}
          </p>
          {#if n.preview?.length}
            <ul class="mt-3 space-y-2.5">
              {#each n.preview as p, i (i)}
                <li>
                  <TopicTag topic={p.topic} />
                  <p class="mt-0.5 line-clamp-2 text-sm">
                    {#if p.document}<a href="/documents/{encodeURIComponent(p.document)}" class="text-slate-800 dark:text-slate-200">{p.title.replace(/^\*/, '')}</a>{:else}{p.title.replace(/^\*/, '')}{/if}
                  </p>
                </li>
              {/each}
            </ul>
          {/if}
          <a href={n.path} class="mt-3 block text-sm font-semibold">See the {n.agendaItems ? 'full agenda' : 'meeting'} →</a>
        </section>
      {/if}

      <section class="card p-5" aria-labelledby="your-district">
        <p class="label">Your district</p>
        {#if district}
          <h2 id="your-district" class="mt-1 text-lg font-bold">District {district}</h2>
          {#if mine.length}
            <div class="mt-2 flex -space-x-1">
              {#each mine as c (c.slug)}<a href="/councilors/{c.slug}" class="hover:no-underline"><Avatar name={c.name} photo={c.photo} district={district} size="md" ring /></a>{/each}
            </div>
            <p class="mt-2 text-sm text-slate-600 dark:text-slate-400">
              {#each mine as c, i (c.slug)}{i ? (i === mine.length - 1 ? ' and ' : ', ') : ''}<a href="/councilors/{c.slug}">{c.name.split(' ').slice(-1)[0]}</a>{/each} represent you.
            </p>
          {/if}
          <a href="/documents?area={layer}:{district}" class="mt-2 block text-sm font-semibold">What's happening in District {district} →</a>
        {:else}
          <h2 id="your-district" class="mt-1 text-lg font-bold">Who represents you?</h2>
          <p class="mt-1 text-sm text-slate-600 dark:text-slate-400">Find your district to see your councilors and what's happening near you.</p>
          <a href="/councilors" class="mt-2 block text-sm font-semibold">Find your district →</a>
        {/if}
      </section>

      {#if week.topics.length}
        <section class="card p-5" aria-labelledby="by-topic">
          <h2 id="by-topic" class="label">{isThisWeek ? 'This week' : 'That week'} by topic</h2>
          <ul class="mt-3 space-y-2">
            {#each week.topics as t (t.key)}
              <li class="grid grid-cols-[7.5rem_minmax(0,1fr)_1.5rem] items-center gap-2.5">
                <TopicTag topic={t} href="/documents?topic={t.key}&since={week.since}&until={week.until}" />
                <span class="h-2 rounded-full bg-slate-100 dark:bg-slate-800"><span class="block h-2 rounded-full {topicBar[t.key] ?? 'bg-slate-400'}" style="width: {(t.count / topicMax) * 100}%"></span></span>
                <span class="text-right text-xs font-semibold">{t.count}</span>
              </li>
            {/each}
          </ul>
        </section>
      {/if}
    </aside>
  </div>
  <p class="mt-6 text-xs text-slate-500 dark:text-slate-400">
    Outcomes are the council's own recorded actions; vote counts are from the roll calls. Topics are worked out from each item's bureau and title.
  </p>
{/if}
