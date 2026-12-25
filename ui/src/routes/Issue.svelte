<script>
  import { getJSON, postJSON } from '../lib/api.js';
  import { config } from '../lib/config.svelte.js';
  import { formatDate, human } from '../lib/format.js';
  import { navigate } from '../lib/router.svelte.js';
  import DocRef from '../lib/DocRef.svelte';
  import TopicTag from '../lib/TopicTag.svelte';
  import OutcomePill from '../lib/OutcomePill.svelte';
  import VoteBar from '../lib/VoteBar.svelte';
  import Evidence from '../lib/Evidence.svelte';
  import IssueSearches from '../lib/IssueSearches.svelte';
  import PersonName from '../lib/PersonName.svelte';
  import { docOutcome, outcomeDot, shortDate } from '../lib/outcome.js';

  let { slug } = $props();

  let issue = $state(null);
  let error = $state(null);
  let editing = $state(false);
  let title = $state('');
  let summary = $state('');
  let busy = $state(false);
  let actionError = $state('');
  let addNumber = $state('');
  let confirmDelete = $state(false);

  function show(d) {
    issue = d;
    document.title = `${d.title} · civic`;
  }
  getJSON('/api/issues/' + encodeURIComponent(slug))
    .then(show)
    .catch((e) => (error = e));

  async function act(path, body) {
    busy = true;
    actionError = '';
    try {
      show(await postJSON(path, body));
      return true;
    } catch (e) {
      actionError = e.message;
      return false;
    } finally {
      busy = false;
    }
  }

  function startEdit() {
    title = issue.title;
    summary = issue.summary;
    editing = true;
  }
  async function save() {
    if (await act('/api/issues/' + issue.id, { title, summary })) editing = false;
  }
  const member = (number, status) => act(`/api/issues/${issue.id}/documents`, { number, status });
  async function add(e) {
    e.preventDefault();
    if (addNumber.trim() && (await member(addNumber.trim(), 'approved'))) addNumber = '';
  }
  async function approveIssue() {
    await act('/api/issues/' + issue.id, { status: 'approved' });
    if (issue.slug !== slug) navigate('/issues/' + issue.slug, { replace: true });
  }
  async function remove() {
    busy = true;
    try {
      await postJSON(`/api/issues/${issue.id}/delete`);
      navigate('/issues');
    } catch (e) {
      actionError = e.message;
      busy = false;
    }
  }

  let approved = $derived(issue ? issue.documents.filter((d) => d.status === 'approved') : []);
  let additions = $derived(issue ? issue.documents.filter((d) => d.status !== 'approved') : []);
  let g = $derived(issue?.glance);
  // A one-sentence story from the recorded facts.
  let story = $derived.by(() => {
    if (!issue || !g) return '';
    const n = approved.length;
    const parts = [`${n} ${n === 1 ? 'document' : 'documents'}`];
    if (g.meetings) parts.push(`across ${g.meetings} ${g.meetings === 1 ? 'meeting' : 'meetings'}`);
    if (issue.firstDate) parts.push(`since ${formatDate(issue.firstDate)}`);
    let out = parts.join(' ') + '.';
    if (g.latest) out += ` Latest: ${g.latestLabel.toLowerCase()}${g.latestDate ? ' on ' + formatDate(g.latestDate) : ''}.`;
    if (g.next) out += ` Next up ${formatDate(g.next)}.`;
    else if (g.settled) out += ' Nothing more is scheduled.';
    return out;
  });
  const memberOutcome = (d) => docOutcome({ status: d.docStatus, statusRaw: d.docStatusRaw, tally: d.tally });
  // Most decisive outcome per day, for timeline dots.
  const rank = { passed: 0, failed: 1, withdrawn: 2, advanced: 3, referred: 4, delayed: 5, heard: 6 };
  const dayOutcome = (day) => day.entries.map((t) => t.outcome).sort((a, b) => (rank[a] ?? 9) - (rank[b] ?? 9))[0];

  let timeline = $derived.by(() => {
    if (!issue) return [];
    const days = [];
    for (const t of issue.timeline) {
      let day = days.at(-1);
      if (!day || day.date !== t.date) days.push((day = { date: t.date, entries: [] }));
      day.entries.push(t);
    }
    return days;
  });
</script>

<a href="/issues" class="text-sm font-medium">← All issues</a>

{#if error}
  <div class="card mt-4 p-8 text-center">
    <p class="font-medium">{error.status === 404 ? `There is no issue "${slug}".` : `Couldn't load this issue: ${error.message}`}</p>
  </div>
{:else if !issue}
  <div class="mt-4 h-40 animate-pulse rounded-xl bg-slate-200 dark:bg-slate-800"></div>
{:else}
  <header class="mt-4">
    {#if issue.status !== 'approved'}
      <div class="mb-3 flex flex-wrap items-center gap-3 rounded-lg bg-amber-50 px-3 py-2 text-sm text-amber-900 dark:bg-amber-950 dark:text-amber-200">
        Suggested issue, not yet approved.
        {#if !config.readOnly}<button class="btn-primary" onclick={approveIssue} disabled={busy}>Approve</button>{/if}
      </div>
    {/if}
    {#if editing}
      <label class="block"><span class="label">Title</span><input class="input mt-1 text-lg font-semibold" bind:value={title} /></label>
      <label class="mt-3 block"
        ><span class="label">Summary</span>
        <textarea class="input mt-1" rows="3" bind:value={summary} placeholder="What this issue is about, in neutral terms."></textarea>
      </label>
      <div class="mt-3 flex gap-2">
        <button class="btn-primary" onclick={save} disabled={busy || !title.trim()}>Save</button>
        <button class="btn" onclick={() => (editing = false)} disabled={busy}>Cancel</button>
      </div>
    {:else}
      <div class="flex flex-wrap items-start justify-between gap-3">
        <h1 class="text-xl leading-snug font-semibold tracking-tight text-balance sm:text-2xl">{issue.title}</h1>
        {#if !config.readOnly}<button class="btn" onclick={startEdit}>Edit</button>{/if}
      </div>
      {#if g?.topic}<div class="mt-2"><TopicTag topic={g.topic} href={'/documents?topic=' + g.topic.key} /></div>{/if}
      {#if issue.summary}<p class="mt-2 max-w-3xl text-slate-700 dark:text-slate-300">{issue.summary}</p>{/if}
      {#if story}<p class="mt-2 max-w-3xl text-sm font-medium text-slate-800 dark:text-slate-200">{story}</p>{/if}
    {/if}
    {#if actionError}<p class="mt-2 text-sm text-rose-700 dark:text-rose-400">{actionError}</p>{/if}
  </header>

  {#if g?.dots?.length}
    <section class="card mt-5 p-4">
      <p class="label">Over time</p>
      <ol class="mt-3 flex overflow-x-auto pb-1">
        {#each g.dots as d, i (i)}
          <li class="min-w-[4.5rem] flex-1">
            <div class="flex items-center">
              <span class="size-3 shrink-0 rounded-full {outcomeDot[d.outcome] ?? outcomeDot.heard}" title={d.outcome}></span>
              {#if i < g.dots.length - 1}<span class="h-0.5 flex-1 bg-slate-200 dark:bg-slate-700"></span>{/if}
            </div>
            <p class="mt-1 text-[11px] text-slate-600 dark:text-slate-400">{shortDate(d.date)}</p>
          </li>
        {/each}
      </ol>
      {#if g.introducedBy?.length || g.movers?.length || g.amendments}
        <div class="mt-4 grid gap-3 border-t border-slate-100 pt-3 text-sm sm:grid-cols-3 dark:border-slate-800">
          {#if g.introducedBy?.length}<div><p class="label">Brought by</p><p class="mt-0.5">{g.introducedBy.join(', ')}</p></div>{/if}
          {#if g.movers?.length}<div><p class="label">Moved motions</p><p class="mt-0.5">{#each g.movers as n, i (i)}{i ? ', ' : ''}<PersonName {n} />{/each}</p></div>{/if}
          <div><p class="label">Amendments</p><p class="mt-0.5">{g.amendments}</p></div>
        </div>
      {/if}
    </section>
  {/if}

  <div class="mt-6 grid gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
    <section class="card p-5">
      <h2 class="text-base font-semibold">Timeline</h2>
      {#if timeline.length === 0}
        <p class="mt-3 text-sm text-slate-500">No history recorded for these documents.</p>
      {:else}
        <ol class="relative mt-4 space-y-6 border-l border-slate-200 pl-6 dark:border-slate-800">
          {#each timeline as day (day.date)}
            <li class="relative">
              <span class="absolute top-1.5 -left-[1.92rem] size-3 rounded-full border-2 border-white dark:border-slate-900 {outcomeDot[dayOutcome(day)] ?? 'bg-sky-500'}"></span>
              <time class="text-sm font-semibold">{formatDate(day.date) || 'Date not shown'}</time>
              <ul class="mt-1.5 space-y-1.5">
                {#each day.entries as t, i (i)}
                  <li class="text-sm">
                    <a href={'/documents/' + encodeURIComponent(t.number)} class="font-mono">{t.number}</a>
                    <span class="font-medium">{t.outcomeLabel || t.actionRaw || human(t.action)}</span>
                    {#if t.outcomeLabel && t.actionRaw && t.outcomeLabel.toLowerCase() !== t.actionRaw.toLowerCase()}<span class="text-xs text-slate-500">({t.actionRaw})</span>{/if}
                    {#if t.meeting}<a href={t.meeting} class="text-slate-500">· {t.body || 'meeting'}</a>{:else if t.body}<span class="text-slate-500">· {t.body}</span>{/if}
                  </li>
                {/each}
              </ul>
            </li>
          {/each}
        </ol>
      {/if}
    </section>

    <aside class="space-y-6">
      <section class="card p-5">
        <h2 class="text-base font-semibold">Documents <span class="font-normal text-slate-500">({approved.length})</span></h2>
        <ul class="mt-3 space-y-3 text-sm">
          {#each approved as d (d.number)}
            {@const o = memberOutcome(d)}
            <li class="rounded-lg border border-slate-100 p-3 dark:border-slate-800">
              <div class="flex items-center justify-between gap-2">
                <span><DocRef doc={{ ...d, stored: true }} showTitle={false} /> <span class="text-xs text-slate-500">{human(d.docType)}</span></span>
                <OutcomePill key={o.key} label={o.label} title={d.docStatusRaw} />
              </div>
              <p class="mt-1 text-slate-700 dark:text-slate-300">{d.title}</p>
              <VoteBar tally={d.tally} label={false} class="mt-2" />
              {#if !config.readOnly && issue.status === 'approved'}
                <button class="mt-0.5 text-xs text-slate-500 hover:text-rose-700" onclick={() => member(d.number, 'rejected')} disabled={busy}>Remove from issue</button>
              {/if}
            </li>
          {/each}
        </ul>
        {#if !config.readOnly && issue.status === 'approved'}
          <form class="mt-4 flex gap-2" onsubmit={add}>
            <label class="sr-only" for="add-doc">Document number</label>
            <input id="add-doc" class="input py-1" placeholder="Add document, e.g. 2026-312" bind:value={addNumber} />
            <button class="btn" disabled={busy || !addNumber.trim()}>Add</button>
          </form>
        {/if}
      </section>

      {#if additions.length}
        <section class="card p-5">
          <h2 class="text-base font-semibold">{issue.status === 'approved' ? 'Suggested additions' : 'Suggested documents'}</h2>
          <ul class="mt-3 space-y-3 text-sm">
            {#each additions as d (d.number)}
              <li>
                <DocRef doc={{ ...d, stored: true }} />
                {#if d.evidence}<Evidence text={d.evidence} />{/if}
                {#if !config.readOnly && issue.status === 'approved'}
                  <div class="mt-1.5 flex gap-2">
                    <button class="btn-primary py-1" onclick={() => member(d.number, 'approved')} disabled={busy}>Add</button>
                    <button class="btn py-1" onclick={() => member(d.number, 'rejected')} disabled={busy}>Not part of it</button>
                  </div>
                {/if}
              </li>
            {/each}
          </ul>
        </section>
      {/if}

      {#if !config.readOnly && issue.status === 'approved'}<IssueSearches {issue} {act} {busy} />{/if}

      {#if !config.readOnly}
        {#if confirmDelete}
          <div class="flex flex-wrap items-center gap-2 text-sm">
            <span>Delete this issue? Its documents stay.</span>
            <button class="btn" onclick={remove} disabled={busy}>Delete</button>
            <button class="btn" onclick={() => (confirmDelete = false)} disabled={busy}>Keep</button>
          </div>
        {:else}
          <button class="text-sm text-slate-500 hover:text-rose-700" onclick={() => (confirmDelete = true)} disabled={busy}>Delete this issue</button>
        {/if}
      {/if}
    </aside>
  </div>
{/if}
