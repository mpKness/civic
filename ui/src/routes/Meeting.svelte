<script>
  import { getJSON } from '../lib/api.js';
  import { formatDate, formatClock, formatWeekday, human, today, siteOf } from '../lib/format.js';
  import StatusBadge from '../lib/StatusBadge.svelte';
  import EventDetail from '../lib/EventDetail.svelte';
  import Avatar from '../lib/Avatar.svelte';
  import TopicTag from '../lib/TopicTag.svelte';
  import OutcomePill from '../lib/OutcomePill.svelte';
  import VoteBar from '../lib/VoteBar.svelte';
  import { outcomeWords, outcomeDot } from '../lib/outcome.js';

  let { date, body } = $props();

  const todayStr = today();
  let m = $state(null);
  let error = $state(null);
  let open = $state({});

  getJSON(`/api/meetings/${encodeURIComponent(date)}/${encodeURIComponent(body)}`)
    .then((r) => {
      m = r;
      document.title = `${r.body}, ${formatDate(r.date)} · civic`;
      // Items with recorded votes start open.
      for (const [i, it] of r.agenda.entries()) open[i] = hasDetail(it.event) && r.agenda.length <= 6;
    })
    .catch((e) => (error = e));

  function hasDetail(e) {
    return !!e && (e.motions.length > 0 || e.rollCalls.length > 0 || e.notes.length > 0);
  }

  let upcoming = $derived(m && m.date >= todayStr && !m.sessions.some((s) => s.status));
  let multiSession = $derived(m && m.sessions.length > 1);

  // Consecutive items of the same session and agenda section share a heading.
  let sections = $derived.by(() => {
    if (!m) return [];
    const out = [];
    m.agenda.forEach((it, i) => {
      const k = it.section || it.event?.agendaKind || 'Agenda';
      const last = out.at(-1);
      if (last && last.kind === k && last.session === it.session) last.items.push([i, it]);
      else out.push({ kind: k, session: it.session, first: !last || last.session !== it.session, items: [[i, it]] });
    });
    return out;
  });

  function sessionLabel(s) {
    if (!s?.startsAt) return 'Session';
    return `${formatWeekday(s.startsAt)} ${formatClock(s.startsAt)}`;
  }

  // The item's main vote as a tally: the last roll call not on an amendment.
  function tallyOf(e) {
    if (!e) return null;
    const rcs = [...e.motions.filter((x) => !x.amendment).flatMap((x) => x.rollCalls), ...e.rollCalls];
    const rc = rcs.at(-1);
    if (!rc) return null;
    const t = { yes: 0, no: 0, absent: 0, other: 0 };
    for (const g of rc.groups) {
      const k = g.value === 'yes' || g.value === 'no' ? g.value : g.value === 'absent' || g.value === 'excused' ? 'absent' : 'other';
      t[k] += g.names.length;
    }
    return t;
  }
  const outcomeOrder = ['passed', 'failed', 'advanced', 'delayed', 'referred', 'withdrawn', 'heard'];
  let results = $derived(m ? outcomeOrder.filter((k) => m.outcomes?.[k]).map((k) => ({ key: k, n: m.outcomes[k] })) : []);
  let present = $derived(m ? m.attendance.filter((a) => a.present) : []);
  let absent = $derived(m ? m.attendance.filter((a) => !a.present) : []);
  let closeDocs = $derived(m ? new Set(m.closeVotes.map((c) => c.document)) : new Set());
  let portland = $derived(m && m.council !== 'metro-council');

  // Show all items, only those with a vote, or only close votes.
  let show = $state('all');
  const voted = (it) => !!tallyOf(it.event);
  const keep = (it) => show === 'all' || (show === 'votes' ? voted(it) : closeDocs.has(it.document));
  let shownSections = $derived(sections.map((s) => ({ ...s, items: s.items.filter(([, it]) => keep(it)) })).filter((s) => s.items.length));

  let allOpen = $derived(m ? m.agenda.every((it, i) => open[i] || !hasDetail(it.event)) : false);
  function toggleAll() {
    const v = !allOpen;
    m.agenda.forEach((it, i) => (open[i] = v && hasDetail(it.event)));
  }
</script>

<a href="/meetings" class="text-sm font-medium">← All meetings</a>

{#if error}
  <div class="card mt-4 p-8 text-center">
    {#if error.status === 404}
      <p class="font-medium">No meeting of that body on that date is in the database.</p>
    {:else}
      <p class="font-medium text-rose-700 dark:text-rose-400">Couldn't load this meeting: {error.message}</p>
    {/if}
  </div>
{:else if !m}
  <div class="mt-4 animate-pulse space-y-3">
    <div class="h-8 w-80 rounded bg-slate-200 dark:bg-slate-800"></div>
    <div class="h-64 rounded-xl bg-slate-200 dark:bg-slate-800"></div>
  </div>
{:else}
  <header class="mt-4 flex flex-wrap items-end justify-between gap-3">
    <div>
      <p class="text-sm font-medium text-slate-600 dark:text-slate-400">
        {formatDate(m.date)}{#if m.startsAt && !multiSession}, {formatClock(m.startsAt)}{/if}
        {#if upcoming}<span class="ml-1 rounded-full bg-sky-100 px-2 py-0.5 text-xs font-medium text-sky-800 dark:bg-sky-500/10 dark:text-sky-300">Upcoming</span>{/if}
      </p>
      <h1 class="mt-0.5 text-2xl font-semibold tracking-tight">{m.body}</h1>
      <p class="mt-1 text-sm text-slate-600 dark:text-slate-400">
        {#if upcoming && m.agendaItems}
          {m.agendaItems} agenda {m.agendaItems === 1 ? 'item' : 'items'}
        {:else if upcoming}
          {m.items} {m.items === 1 ? 'document' : 'documents'} scheduled · agenda not published yet
        {:else}
          {m.items} {m.items === 1 ? 'document' : 'documents'} heard{m.rollCalls ? ` · ${m.rollCalls} roll ${m.rollCalls === 1 ? 'call' : 'calls'}` : ''}
        {/if}
        {#if m.status}· {m.status}{/if}
        {#if m.agendaUrl}· <a href={m.agendaUrl} target="_blank" rel="noopener">Agenda on {siteOf(m.agendaUrl)} ↗</a>{/if}
      </p>
    </div>
    {#if m.agenda.some((it) => hasDetail(it.event))}
      <button class="text-sm font-medium text-sky-700 hover:underline dark:text-sky-400" onclick={toggleAll}>{allOpen ? 'Collapse all' : 'Expand all'}</button>
    {/if}
  </header>

  {#if m.others.length}
    <p class="mt-3 text-sm text-slate-600 dark:text-slate-400">
      Same day:
      {#each m.others as o, i (o.path)}{#if i > 0}, {/if}<a href={o.path}>{o.body}</a>{/each}
    </p>
  {/if}

  {#if !upcoming && (results.length || m.attendance.length)}
    <section class="card mt-5 grid gap-px overflow-hidden bg-slate-100 md:grid-cols-[1.3fr_1fr] dark:bg-slate-800">
      <div class="bg-white p-4 dark:bg-slate-900">
        <p class="label">What happened</p>
        {#if results.length}
          <p class="mt-1.5 text-lg font-semibold">{results.map((r) => `${r.n} ${outcomeWords[r.key]}`).join(', ')}</p>
          <div class="mt-2 flex flex-wrap gap-1" aria-hidden="true">
            {#each results as r (r.key)}{#each Array(r.n) as _, i (i)}<span class="size-2.5 rounded-full {outcomeDot[r.key]}"></span>{/each}{/each}
          </div>
        {:else}
          <p class="mt-1.5 text-sm text-slate-500 dark:text-slate-400">No outcomes recorded.</p>
        {/if}
        <p class="mt-2 text-xs text-slate-500 dark:text-slate-400">
          {m.rollCallCount} roll {m.rollCallCount === 1 ? 'call' : 'calls'}{m.closeVotes.length ? ` · ${m.closeVotes.length} close ${m.closeVotes.length === 1 ? 'vote' : 'votes'}` : ''}
        </p>
      </div>
      {#if m.attendance.length}
        <div class="bg-white p-4 dark:bg-slate-900">
          <p class="label">Who was there <span class="normal-case">· {present.length} of {m.attendance.length}</span></p>
          <ul class="mt-2 flex flex-wrap gap-1.5">
            {#each m.attendance as a (a.name)}
              <li title="{a.name}{a.present ? '' : ': absent'}">
                <a href={a.slug ? '/councilors/' + a.slug : undefined} class="hover:no-underline"><Avatar name={a.name} photo={a.photo} district={a.district} size="sm" faded={!a.present} /></a>
              </li>
            {/each}
          </ul>
          {#if absent.length}<p class="mt-2 text-xs text-slate-500 dark:text-slate-400">Absent: {absent.map((a) => a.short).join(', ')}</p>{/if}
        </div>
      {/if}
    </section>
  {/if}

  {#if portland}
    <p class="mt-3 flex flex-wrap gap-x-4 gap-y-1 text-sm">
      {#if upcoming}<a href="https://www.portland.gov/auditor/council-clerk/engage-council" target="_blank" rel="noopener">How to testify ↗</a>{/if}
      <a href="https://www.youtube.com/playlist?list=PL4m94lCOY10kcH-ufAjNIh1ntElCElA4_" target="_blank" rel="noopener">{upcoming ? 'Watch live' : 'Watch recordings'} on the City's YouTube ↗</a>
    </p>
  {/if}

  {#if !upcoming && m.agenda.some(voted)}
    <div class="mt-5 flex gap-1.5">
      <button class="chip {show === 'all' ? 'chip-on' : ''}" onclick={() => (show = 'all')}>All items</button>
      <button class="chip {show === 'votes' ? 'chip-on' : ''}" onclick={() => (show = 'votes')}>Votes only</button>
      {#if m.closeVotes.length}<button class="chip {show === 'close' ? 'chip-on' : ''}" onclick={() => (show = 'close')}>Close votes</button>{/if}
    </div>
  {/if}

  {#each shownSections as s, si (si)}
    {#if multiSession && s.first}
      <h2 class="mt-8 border-b border-slate-200 pb-1 text-base font-semibold dark:border-slate-800">
        {sessionLabel(m.sessions[s.session])}{#if m.sessions[s.session]?.status}<span class="ml-2 text-sm font-normal text-slate-500 dark:text-slate-400">{m.sessions[s.session].status}</span>{/if}
      </h2>
    {/if}
    <section class="mt-5">
      <h3 class="label">{s.kind}</h3>
      <ol class="card mt-2 divide-y divide-slate-100 dark:divide-slate-800">
        {#each s.items as [i, it] (i)}
          <li class="px-4 py-3.5">
            <div class="flex flex-col gap-2 sm:flex-row sm:items-start sm:gap-4">
              <div class="flex shrink-0 items-center gap-2 sm:w-32 sm:flex-col sm:items-start sm:gap-1">
                {#if it.number}<span class="text-xs font-semibold text-slate-500 dark:text-slate-400">Item {it.number}</span>{/if}
                {#if it.document}
                  <a href="/documents/{encodeURIComponent(it.document)}" class="font-mono text-sm font-medium">{it.document}</a>
                {:else if it.documentNumber && it.sourceUrl}
                  <a href={it.sourceUrl} target="_blank" rel="noopener" class="font-mono text-sm font-medium" title="Not crawled yet: opens {siteOf(it.sourceUrl)}">{it.documentNumber} ↗</a>
                {/if}
                {#if it.docType}<span class="text-xs text-slate-500 dark:text-slate-400">{human(it.docType)}</span>{/if}
              </div>
              <div class="min-w-0 flex-1">
                {#if it.topic || it.emergency}
                  <div class="mb-1 flex flex-wrap gap-1.5">
                    <TopicTag topic={it.topic} />
                    {#if it.emergency}<span class="rounded bg-amber-100 px-1.5 py-0.5 text-[11px] font-semibold text-amber-900 dark:bg-amber-500/15 dark:text-amber-300">Emergency</span>{/if}
                  </div>
                {/if}
                {#if it.document}
                  <a href="/documents/{encodeURIComponent(it.document)}" class="line-clamp-2 text-sm font-medium text-slate-800 dark:text-slate-200">{(it.shortTitle || it.title).replace(/^\*\s*/, "")}</a>
                  {#if it.summary}<p class="mt-0.5 line-clamp-2 text-xs text-slate-600 dark:text-slate-400">{it.summary}</p>{/if}
                {:else}
                  <p class="line-clamp-2 text-sm font-medium text-slate-800 dark:text-slate-200">{it.title || it.section || "Agenda item"}</p>
                {/if}
                {#if it.note || it.timeRequested}
                  <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">{[it.note, it.timeRequested && `${it.timeRequested} requested`].filter(Boolean).join(' · ')}</p>
                {/if}
                {#if it.event || it.disposition || it.documentNumber}
                  <p class="mt-1 text-sm">
                    {#if it.event && upcoming && !it.event.actionRaw}
                      <span class="text-slate-500 dark:text-slate-400">Not heard yet</span>
                    {:else if it.event}
                      <span class="font-medium">{it.event.actionRaw || human(it.event.action) || it.disposition || 'No action recorded'}</span>
                    {:else if it.disposition}
                      <span class="font-medium">{it.disposition}</span>
                    {:else}
                      <span class="text-slate-500 dark:text-slate-400">{upcoming ? 'Not heard yet' : 'No action recorded'}</span>
                    {/if}
                    {#if hasDetail(it.event)}
                      <button class="ml-2 text-xs font-medium text-sky-700 hover:underline dark:text-sky-400" aria-expanded={!!open[i]} onclick={() => (open[i] = !open[i])}>
                        {open[i] ? 'Hide' : 'Show'} {[it.event.motions.length && `${it.event.motions.length} ${it.event.motions.length === 1 ? 'motion' : 'motions'}`, (it.event.rollCalls.length + it.event.motions.reduce((n, x) => n + x.rollCalls.length, 0)) && 'votes'].filter(Boolean).join(' and ') || 'notes'}
                      </button>
                    {/if}
                  </p>
                {/if}
                {#if open[i] && it.event}<EventDetail e={it.event} />{/if}
              </div>
              {#if it.event?.outcome && !(upcoming && !it.event.actionRaw)}
                <div class="flex w-36 shrink-0 flex-col items-start gap-1.5 sm:items-end">
                  <OutcomePill key={it.event.outcome} label={it.event.outcomeLabel} title={it.event.actionRaw} />
                  <VoteBar tally={tallyOf(it.event)} class="w-full" />
                </div>
              {:else if it.document}
                <StatusBadge status={it.status} text={it.statusRaw} />
              {:else if it.documentNumber}
                <span class="shrink-0 self-start rounded bg-slate-100 px-1.5 py-0.5 text-xs text-slate-600 dark:bg-slate-800 dark:text-slate-400">not crawled</span>
              {/if}
            </div>
          </li>
        {/each}
      </ol>
    </section>
  {/each}
  {#if m.agenda.length === 0}
    <div class="card mt-5 p-8 text-center text-sm text-slate-600 dark:text-slate-400">The agenda lists no items yet.</div>
  {/if}
  <p class="mt-3 text-xs text-slate-500 dark:text-slate-400">
    {#if m.ordered}
      Items are in the agenda's own order. Votes come from each document's history.
    {:else}
      Items are grouped by agenda section and ordered by document number within each; this meeting's agenda {upcoming ? "hasn't been published or fetched yet" : "hasn't been fetched"}.
    {/if}
  </p>
{/if}
