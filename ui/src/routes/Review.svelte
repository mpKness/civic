<script>
  import { getJSON, postJSON } from '../lib/api.js';
  import { config } from '../lib/config.svelte.js';
  import { formatDate } from '../lib/format.js';
  import { route, navigate } from '../lib/router.svelte.js';
  import LinkReview from '../lib/LinkReview.svelte';
  import DocRef from '../lib/DocRef.svelte';
  import IssueAdditions from '../lib/IssueAdditions.svelte';
  import AreaReview from '../lib/AreaReview.svelte';

  document.title = 'Review · civic';

  let tab = $derived(['links', 'places'].includes(route.query.get('tab')) ? route.query.get('tab') : 'issues');

  let links = $state(null);
  let linkCounts = $state({});
  let more = $state(false);
  let issues = $state(null);
  let error = $state(null);
  let titles = $state({});
  let busy = $state({});
  let issueErrors = $state({});

  function loadLinks() {
    getJSON('/api/links', { status: 'suggested', limit: 100 })
      .then((d) => {
        links = d.links;
        linkCounts = d.counts;
        more = d.more;
      })
      .catch((e) => (error = e));
  }
  function loadIssues() {
    getJSON('/api/issues', { status: 'suggested' })
      .then((d) => {
        issues = d.issues;
        for (const i of d.issues) titles[i.id] ??= i.title;
      })
      .catch((e) => (error = e));
  }
  // Documents suggested for Issues that are already approved.
  let additions = $state(null);
  let additionCount = $derived((additions ?? []).reduce((n, i) => n + i.documents.length, 0));
  function loadAdditions() {
    getJSON('/api/issue-additions')
      .then((d) => (additions = d.issues))
      .catch((e) => (error = e));
  }
  function additionDone(id, number) {
    additions = additions.map((i) => (i.id === id ? { ...i, documents: i.documents.filter((d) => d.number !== number) } : i)).filter((i) => i.documents.length);
  }
  let areas = $state(null);
  let areaCounts = $state({});
  let areasMore = $state(false);
  let areaBusy = $state({});
  let areaErrors = $state({});
  function loadAreas() {
    getJSON('/api/areas', { status: 'suggested', limit: 200 })
      .then((d) => {
        areas = d.areas;
        areaCounts = d.counts;
        areasMore = d.more;
      })
      .catch((e) => (error = e));
  }
  // One card per document, best first, with its suggested areas.
  let areaGroups = $derived.by(() => {
    const groups = new Map();
    for (const a of areas ?? []) {
      const g = groups.get(a.document.number) ?? { doc: a.document, areas: [] };
      g.areas.push(a);
      groups.set(a.document.number, g);
    }
    return [...groups.values()];
  });
  function areaDone(id) {
    areas = areas.filter((a) => a.id !== id);
    areaCounts.suggested = Math.max(0, (areaCounts.suggested ?? 1) - 1);
    if (areas.length === 0 && areasMore) loadAreas();
  }
  async function decideAll(group, status) {
    const key = group.doc.number;
    areaBusy[key] = true;
    areaErrors[key] = '';
    try {
      for (const a of group.areas) {
        await postJSON('/api/areas/' + a.id, { status });
        areaDone(a.id);
      }
    } catch (e) {
      areaErrors[key] = e.message;
    } finally {
      areaBusy[key] = false;
    }
  }

  loadLinks();
  loadIssues();
  loadAdditions();
  loadAreas();

  function linkDone(id) {
    links = links.filter((l) => l.id !== id);
    linkCounts.suggested = Math.max(0, (linkCounts.suggested ?? 1) - 1);
    if (links.length === 0 && more) loadLinks();
  }

  async function decideIssue(issue, status) {
    busy[issue.id] = true;
    issueErrors[issue.id] = '';
    try {
      const body = { status };
      if (status === 'approved' && titles[issue.id]?.trim() && titles[issue.id] !== issue.title) body.title = titles[issue.id].trim();
      const res = await postJSON('/api/issues/' + issue.id, body);
      issues = issues.filter((i) => i.id !== issue.id);
      if (status === 'approved') navigate('/issues/' + res.slug);
    } catch (e) {
      issueErrors[issue.id] = e.message;
    } finally {
      busy[issue.id] = false;
    }
  }
</script>

<h1 class="text-2xl font-semibold tracking-tight">Review</h1>
<p class="mt-1 max-w-2xl text-sm text-slate-600 dark:text-slate-400">
  civic suggests issues, links between documents and the areas of the city each document is about after every crawl. Nothing is shown on a document until you approve it, and a rejected
  suggestion isn't made again.
</p>
{#if config.serverReadOnly}
  <p class="mt-3 rounded-lg bg-amber-50 px-3 py-2 text-sm text-amber-800 dark:bg-amber-950 dark:text-amber-300">This server is read-only, so suggestions can't be decided here.</p>
{/if}

<div class="mt-5 flex gap-1 border-b border-slate-200 text-sm dark:border-slate-800" role="tablist">
  {#each [['issues', 'Issues', issues && additions ? issues.length + additionCount : null], ['links', 'Links', linkCounts.suggested], ['places', 'Places', areaCounts.suggested]] as [key, label, n] (key)}
    <a
      href={key === 'issues' ? '/review' : '/review?tab=' + key}
      role="tab"
      aria-selected={tab === key}
      class="-mb-px border-b-2 px-3 py-2 font-medium hover:no-underline {tab === key ? 'border-sky-600 text-slate-900 dark:text-white' : 'border-transparent text-slate-600 dark:text-slate-400'}"
    >
      {label}{#if n != null}<span class="ml-1.5 rounded-full bg-slate-100 px-1.5 py-0.5 text-xs dark:bg-slate-800">{n}</span>{/if}
    </a>
  {/each}
</div>

{#if error}
  <p class="mt-4 text-rose-700 dark:text-rose-400">Couldn't load suggestions: {error.message}</p>
{:else if tab === 'issues'}
  {#if !issues || !additions}
    <div class="mt-4 h-40 animate-pulse rounded-xl bg-slate-200 dark:bg-slate-800"></div>
  {:else if issues.length === 0 && additions.length === 0}
    <div class="card mt-4 p-8 text-center text-sm text-slate-600 dark:text-slate-400">No suggested issues right now.</div>
  {:else}
    {#if additions.length}
      <h2 class="mt-5 text-lg font-bold">New for your Issues</h2>
      <IssueAdditions issues={additions} ondone={additionDone} />
    {/if}
    {#if issues.length && additions.length}<h2 class="mt-8 text-lg font-bold">Suggested Issues</h2>{/if}
    <ul class="mt-4 space-y-4">
      {#each issues as issue (issue.id)}
        <li class="card p-5">
          <div class="flex flex-wrap items-baseline justify-between gap-2">
            {#if config.readOnly}
              <h2 class="text-base font-semibold">{issue.title}</h2>
            {:else}
              <label class="min-w-0 flex-1">
                <span class="label">Title</span>
                <input class="input mt-1 font-semibold" bind:value={titles[issue.id]} disabled={busy[issue.id]} />
              </label>
            {/if}
            {#if issue.firstDate}
              <span class="text-xs text-slate-500">{formatDate(issue.firstDate)} to {formatDate(issue.lastDate)}</span>
            {/if}
          </div>
          <ul class="mt-3 space-y-1.5 text-sm">
            {#each issue.documents as d (d.number)}
              <li><DocRef doc={{ ...d, stored: true }} /></li>
            {/each}
          </ul>
          {#if issue.evidence}
            <details class="mt-3 text-xs text-slate-600 dark:text-slate-400">
              <summary class="cursor-pointer">Why these belong together</summary>
              <ul class="mt-1.5 space-y-1 border-l-2 border-slate-200 pl-3 dark:border-slate-700">
                {#each issue.evidence.split('\n') as line, i (i)}<li>{line}</li>{/each}
              </ul>
            </details>
          {/if}
          {#if !config.readOnly}
            <div class="mt-4 flex flex-wrap items-center gap-2">
              <button class="btn-primary" onclick={() => decideIssue(issue, 'approved')} disabled={busy[issue.id]}>Approve issue</button>
              <button class="btn" onclick={() => decideIssue(issue, 'rejected')} disabled={busy[issue.id]}>Reject</button>
              {#if issueErrors[issue.id]}<span class="text-xs text-rose-700 dark:text-rose-400">{issueErrors[issue.id]}</span>{/if}
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
{:else if tab === 'places'}
  {#if !areas}
    <div class="mt-4 h-40 animate-pulse rounded-xl bg-slate-200 dark:bg-slate-800"></div>
  {:else if areas.length === 0}
    <div class="card mt-4 p-8 text-center text-sm text-slate-600 dark:text-slate-400">No suggested places right now.</div>
  {:else}
    <p class="mt-3 text-xs text-slate-500">
      {areaCounts.approved ?? 0} approved · {areaCounts.rejected ?? 0} rejected. Districts and neighborhoods come from addresses on the page (looked up once, then matched to the
      downloaded boundaries) or from names in the text. Approved areas show on the document and in the Documents filter.
    </p>
    <ul class="mt-3 space-y-3">
      {#each areaGroups as g (g.doc.number)}
        <li class="card p-4">
          <DocRef doc={g.doc} />
          <ul class="mt-3 space-y-3 border-t border-slate-100 pt-3 dark:border-slate-800">
            {#each g.areas as a (a.id)}
              <li><AreaReview area={a} onchange={() => areaDone(a.id)} /></li>
            {/each}
          </ul>
          {#if g.areas.length > 1 && !config.readOnly}
            <div class="mt-3 flex flex-wrap items-center gap-2 border-t border-slate-100 pt-3 dark:border-slate-800">
              <button class="btn" onclick={() => decideAll(g, 'approved')} disabled={areaBusy[g.doc.number]}>Approve all {g.areas.length}</button>
              <button class="btn" onclick={() => decideAll(g, 'rejected')} disabled={areaBusy[g.doc.number]}>Reject all</button>
              {#if areaErrors[g.doc.number]}<span class="text-xs text-rose-700 dark:text-rose-400">{areaErrors[g.doc.number]}</span>{/if}
            </div>
          {/if}
        </li>
      {/each}
    </ul>
    {#if areasMore}<p class="mt-3 text-sm text-slate-500">Showing the best 200. Decide some to see more.</p>{/if}
  {/if}
{:else if !links}
  <div class="mt-4 h-40 animate-pulse rounded-xl bg-slate-200 dark:bg-slate-800"></div>
{:else if links.length === 0}
  <div class="card mt-4 p-8 text-center text-sm text-slate-600 dark:text-slate-400">No suggested links right now.</div>
{:else}
  <p class="mt-3 text-xs text-slate-500">
    {linkCounts.approved ?? 0} approved · {linkCounts.rejected ?? 0} rejected. "Cites" comes from a document's text; "related" from similar titles, shared meetings, bureau and sponsor. Pick the type before approving.
  </p>
  <ul class="mt-3 space-y-3">
    {#each links as l (l.id)}
      <li class="card p-4">
        <LinkReview link={l} onchange={() => linkDone(l.id)} />
      </li>
    {/each}
  </ul>
  {#if more}<p class="mt-3 text-sm text-slate-500">Showing the best 100. Decide some to see more.</p>{/if}
{/if}
