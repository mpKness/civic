<script>
  import { getJSON } from '../lib/api.js';
  import { formatDate, human, siteOf } from '../lib/format.js';
  import StatusBadge from '../lib/StatusBadge.svelte';
  import EventDetail from '../lib/EventDetail.svelte';
  import LinkReview from '../lib/LinkReview.svelte';
  import AreaReview from '../lib/AreaReview.svelte';
  import { areaHref, placeKindLabels } from '../lib/areas.js';

  let { number } = $props();

  let doc = $state(null);
  let error = $state(null);

  getJSON('/api/documents/' + encodeURIComponent(number))
    .then((d) => {
      doc = d;
      document.title = `${d.number}: ${d.shortTitle || d.title} · civic`;
    })
    .catch((e) => (error = e));

  const amendmentTone = {
    approved: 'text-emerald-700 dark:text-emerald-400',
    failed: 'text-rose-700 dark:text-rose-400',
    withdrawn: 'text-amber-700 dark:text-amber-400',
  };

  function linkChanged(id, updated) {
    doc.links = updated && updated.status !== 'rejected' ? doc.links.map((l) => (l.id === id ? updated : l)) : doc.links.filter((l) => l.id !== id);
  }

  function areaChanged(id, updated) {
    doc.areas = updated.status === 'rejected' ? doc.areas.filter((a) => a.id !== id) : doc.areas.map((a) => (a.id === id ? updated : a));
  }
  let approvedAreas = $derived(doc ? doc.areas.filter((a) => a.status === 'approved') : []);
  let suggestedAreas = $derived(doc ? doc.areas.filter((a) => a.status === 'suggested') : []);
  // Specific places (addresses, streets, tax lots); named areas show above.
  let namedPlaces = $derived(doc ? doc.places.filter((p) => ['address', 'street', 'taxlot'].includes(p.kind)) : []);
  let showAllPlaces = $state(false);

  const refKind = { ordinance: 'Ordinance', resolution: 'Resolution', document: 'Document', code: 'City Code' };
  let showAllRefs = $state(false);
  // Boilerplate citations (on most documents) go last.
  let refs = $derived(doc ? [...doc.references].sort((a, b) => (a.citedBy >= 10) - (b.citedBy >= 10)) : []);
  let docRefs = $derived(refs.filter((r) => r.status !== 'code'));
  let codeRefs = $derived(refs.filter((r) => r.status === 'code'));

  let maxCount = $derived(doc ? Math.max(1, ...doc.testimony.counts.map((c) => c.count)) : 1);
</script>

<a href="/documents" class="text-sm font-medium">← All documents</a>

{#if error}
  <div class="card mt-4 p-8 text-center">
    {#if error.status === 404}
      <p class="font-medium">Document {number} isn't in the database.</p>
      <p class="mt-2 text-sm text-slate-600 dark:text-slate-400">
        Fetch it with <code class="rounded bg-slate-100 px-1.5 py-0.5 dark:bg-slate-800">civic fetch &lt;url&gt;</code> or include it in a crawl.
      </p>
    {:else}
      <p class="font-medium text-rose-700 dark:text-rose-400">Couldn't load this document: {error.message}</p>
    {/if}
  </div>
{:else if !doc}
  <div class="mt-4 animate-pulse space-y-3">
    <div class="h-6 w-40 rounded bg-slate-200 dark:bg-slate-800"></div>
    <div class="h-8 w-3/4 rounded bg-slate-200 dark:bg-slate-800"></div>
    <div class="h-40 rounded-xl bg-slate-200 dark:bg-slate-800"></div>
  </div>
{:else}
  <header class="mt-4">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-2">
      <span class="font-mono text-sm font-medium text-slate-600 dark:text-slate-400">{doc.number}</span>
      <span class="text-sm text-slate-500">·</span>
      <span class="text-sm text-slate-600 dark:text-slate-400">{human(doc.docType)}</span>
      <StatusBadge status={doc.status} text={doc.statusRaw} />
      {#if doc.amendedByBody}
        <span class="rounded-full bg-slate-100 px-2 py-0.5 text-xs font-medium text-slate-700 dark:bg-slate-800 dark:text-slate-300">Amended</span>
      {/if}
    </div>
    <h1 class="mt-2 text-xl leading-snug font-semibold tracking-tight text-balance sm:text-2xl">{doc.title}</h1>
    {#if doc.shortTitle}
      <p class="mt-1 text-slate-600 dark:text-slate-400">{doc.shortTitle}</p>
    {/if}
  </header>

  <div class="mt-6 grid gap-6 lg:grid-cols-[minmax(0,1fr)_18rem]">
    <div class="space-y-6">
      <section class="card p-5">
        <h2 class="text-base font-semibold">History</h2>
        {#if doc.events.length === 0}
          <p class="mt-3 text-sm text-slate-500">No history recorded.</p>
        {:else}
          <ol class="relative mt-4 space-y-6 border-l border-slate-200 pl-6 dark:border-slate-800">
            {#each doc.events as e (e.seq)}
              <li class="relative">
                <span class="absolute top-1.5 -left-[1.92rem] size-3 rounded-full border-2 border-white bg-sky-500 dark:border-slate-900"></span>
                <div class="flex flex-wrap items-baseline gap-x-2 gap-y-1">
                  <time class="text-sm font-semibold">{formatDate(e.date) || 'Date not shown'}</time>
                  {#if e.meeting}
                    <a href={e.meeting} class="text-sm">{e.body || 'Meeting'}</a><span class="text-sm text-slate-500 dark:text-slate-400">{e.agendaKind ? ` · ${e.agendaKind}` : ''}</span>
                  {:else}
                    <span class="text-sm text-slate-500 dark:text-slate-400">{e.body || 'Unknown body'}{e.agendaKind ? ` · ${e.agendaKind}` : ''}</span>
                  {/if}
                  {#if e.agendaUrl}<a class="text-xs" href={e.agendaUrl} target="_blank" rel="noopener">Agenda ↗</a>{/if}
                </div>
                <p class="mt-1 font-medium">{e.actionRaw || human(e.action)}</p>

                <EventDetail {e} />
              </li>
            {/each}
          </ol>
        {/if}
      </section>

      {#if doc.links.length}
        <section class="card p-5">
          <h2 class="text-base font-semibold">Related documents <span class="font-normal text-slate-500">({doc.links.length})</span></h2>
          <ul class="mt-3 divide-y divide-slate-100 dark:divide-slate-800">
            {#each doc.links as l (l.id)}
              <li class="py-3 first:pt-0 last:pb-0">
                {#if l.status === 'suggested'}<span class="mb-1 inline-block rounded bg-amber-50 px-1.5 py-0.5 text-xs font-medium text-amber-800 dark:bg-amber-950 dark:text-amber-300">Suggested</span>{/if}
                <LinkReview link={l} from={doc.number} onchange={(u) => linkChanged(l.id, u)} />
              </li>
            {/each}
          </ul>
        </section>
      {/if}

      {#if doc.references.length}
        <section class="card p-5">
          <h2 class="text-base font-semibold">Cited in the text <span class="font-normal text-slate-500">({doc.references.length})</span></h2>
          <ul class="mt-3 space-y-3 text-sm">
            {#each showAllRefs ? docRefs : docRefs.slice(0, 6) as r (r.kind + r.value)}
              <li>
                <span class="font-medium">{refKind[r.kind] ?? r.kind} {r.value}</span>
                {#if r.status === 'stored'}
                  <a href={'/documents/' + encodeURIComponent(r.target)} class="ml-1 font-mono text-xs">{r.target}</a>
                {:else if r.status === 'listed'}
                  <a href={r.listedUrl} target="_blank" rel="noopener" class="ml-1 text-xs">on portland.gov ↗</a>
                  <span class="text-xs text-slate-500">(not crawled)</span>
                {:else}
                  <span class="ml-1 text-xs text-slate-500" title="Older than portland.gov's council records, or not a council document">no match</span>
                {/if}
                {#if r.citedBy >= 10}<span class="ml-1 text-xs text-slate-500">· on {r.citedBy} documents</span>{/if}
                <p class="mt-0.5 text-xs text-slate-600 dark:text-slate-400">{r.context}</p>
              </li>
            {/each}
          </ul>
          {#if docRefs.length > 6}
            <button class="mt-3 text-sm font-medium text-sky-700 dark:text-sky-400" onclick={() => (showAllRefs = !showAllRefs)}>
              {showAllRefs ? 'Show fewer' : `Show all ${docRefs.length}`}
            </button>
          {/if}
          {#if codeRefs.length}
            <p class="mt-4 text-xs text-slate-600 dark:text-slate-400">
              <span class="label">City Code</span><br />
              {codeRefs.map((r) => r.value.replace(/^\w/, (c) => c.toUpperCase())).join(' · ')}
            </p>
          {/if}
        </section>
      {/if}

      {#if doc.amendments.length}
        <section class="card p-5">
          <h2 class="text-base font-semibold">Amendments <span class="font-normal text-slate-500">({doc.amendments.length})</span></h2>
          <ul class="mt-3 divide-y divide-slate-100 dark:divide-slate-800">
            {#each doc.amendments as a, i (i)}
              <li class="flex flex-wrap items-baseline justify-between gap-2 py-2.5 text-sm">
                {#if a.url}<a href={a.url} target="_blank" rel="noopener">{a.label}</a>{:else}<span>{a.label}</span>{/if}
                <span class="text-xs font-medium {amendmentTone[a.status] ?? 'text-slate-500'}">
                  {a.statusRaw || human(a.status)}{a.offeredOn ? ` · ${formatDate(a.offeredOn)}` : ''}
                </span>
              </li>
            {/each}
          </ul>
        </section>
      {/if}

      <section class="card p-5">
        <h2 class="text-base font-semibold">Written testimony <span class="font-normal text-slate-500">({doc.testimony.total})</span></h2>
        {#if doc.testimony.total === 0}
          {#if doc.council === 'metro-council'}
            <p class="mt-2 text-sm text-slate-500 dark:text-slate-400">Metro doesn't publish written testimony as web entries. Testimony, when there is any, is in the meeting packet and the files above.</p>
          {:else}
            <p class="mt-2 text-sm text-slate-500 dark:text-slate-400">None published as web entries. Check the files for testimony PDFs.</p>
          {/if}
        {:else}
          <div class="mt-3 space-y-2">
            {#each doc.testimony.counts as c (c.position)}
              <div class="grid grid-cols-[10rem_1fr_3rem] items-center gap-3 text-sm">
                <span class="truncate text-slate-700 dark:text-slate-300">{c.position}</span>
                <div class="h-2 rounded-full bg-slate-100 dark:bg-slate-800">
                  <div class="h-2 rounded-full bg-sky-500" style="width: {(100 * c.count) / maxCount}%"></div>
                </div>
                <span class="text-right font-medium tabular-nums">{c.count}</span>
              </div>
            {/each}
          </div>
          <div class="mt-5 space-y-5">
            {#if doc.testimony.organizations.length}
              <div>
                <h3 class="label">Organizations and officials</h3>
                <ul class="mt-1.5 max-h-80 divide-y divide-slate-100 overflow-auto text-sm dark:divide-slate-800">
                  {#each doc.testimony.organizations as t, i (i)}
                    <li class="flex justify-between gap-3 py-1.5">
                      <span>{t.name}{#if t.count > 1}<span class="ml-1.5 text-xs text-slate-500">×{t.count}</span>{/if}</span>
                      <span class="shrink-0 text-slate-600 dark:text-slate-400">{t.position}</span>
                    </li>
                  {/each}
                </ul>
              </div>
            {/if}
            {#if doc.testimony.affiliated.length}
              <div>
                <h3 class="label">Individuals who named a group</h3>
                <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">Only the group is shown. The person's name is withheld.</p>
                <ul class="mt-1.5 max-h-80 divide-y divide-slate-100 overflow-auto text-sm dark:divide-slate-800">
                  {#each doc.testimony.affiliated as t, i (i)}
                    <li class="flex justify-between gap-3 py-1.5">
                      <span>{t.name}<span class="ml-1.5 text-xs text-slate-500 italic">{t.count > 1 ? `${t.count} individuals` : 'individual'}</span></span>
                      <span class="shrink-0 text-slate-600 dark:text-slate-400">{t.position}</span>
                    </li>
                  {/each}
                </ul>
              </div>
            {/if}
            {#if doc.testimony.private.total}
              <div>
                <h3 class="label">Other individuals</h3>
                <p class="mt-1 text-sm">
                  {doc.testimony.private.total} {doc.testimony.private.total === 1 ? 'person' : 'people'}<span class="text-slate-600 dark:text-slate-400">: {doc.testimony.private.counts.map((c) => `${c.position} ${c.count}`).join(' · ')}</span>
                </p>
              </div>
            {/if}
            <p class="text-xs text-slate-500 dark:text-slate-400">Names of private individuals are not shown. Organizations and officials are.</p>
          </div>
        {/if}
      </section>
    </div>

    <aside class="space-y-6">
      <section class="card p-5">
        <dl class="space-y-3 text-sm">
          {#each doc.identifiers as id (id.label + id.value)}
            <div><dt class="label">{id.label}</dt><dd class="mt-0.5 font-mono">{id.value}</dd></div>
          {/each}
          {#if doc.introducedBy}<div><dt class="label">Introduced by</dt><dd class="mt-0.5">{doc.introducedBy}</dd></div>{/if}
          {#if doc.department}<div><dt class="label">Department</dt><dd class="mt-0.5">{doc.department}</dd></div>{/if}
          {#if doc.finalActionDate}<div><dt class="label">Final action</dt><dd class="mt-0.5">{formatDate(doc.finalActionDate)}</dd></div>{/if}
          {#if doc.effectiveDate}<div><dt class="label">Effective</dt><dd class="mt-0.5">{formatDate(doc.effectiveDate)}</dd></div>{/if}
          {#if doc.issues.length}
            <div>
              <dt class="label">Issues</dt>
              <dd class="mt-0.5">
                {#each doc.issues as i, n (i.slug)}{n ? ', ' : ''}<a href={'/issues/' + encodeURIComponent(i.slug)}>{i.title}</a>{/each}
              </dd>
            </div>
          {/if}
        </dl>
        {#if doc.sourceUrl}
          <a class="mt-4 block text-sm font-medium" href={doc.sourceUrl} target="_blank" rel="noopener">View on {siteOf(doc.sourceUrl)} ↗</a>
        {/if}
        {#if doc.fetchedAt}
          <p class="mt-1 text-xs text-slate-500">Fetched {new Date(doc.fetchedAt).toLocaleString()}</p>
        {/if}
      </section>

      {#if doc.areas.length || namedPlaces.length}
        <section class="card p-5">
          <h2 class="text-base font-semibold">Where in the city</h2>
          {#if approvedAreas.length}
            <ul class="mt-3 flex flex-wrap gap-1.5">
              {#each approvedAreas as a (a.id)}
                <li><a href={areaHref(a)} class="inline-block rounded-full bg-sky-50 px-2.5 py-1 text-xs font-medium text-sky-800 hover:no-underline dark:bg-sky-950 dark:text-sky-300">{a.label}</a></li>
              {/each}
            </ul>
          {/if}
          {#if suggestedAreas.length}
            <p class="mt-3 text-xs font-medium text-amber-800 dark:text-amber-300">Suggested, not yet reviewed</p>
            <ul class="mt-2 space-y-3">
              {#each suggestedAreas as a (a.id)}
                <li><AreaReview area={a} compact onchange={(u) => areaChanged(a.id, u)} /></li>
              {/each}
            </ul>
          {/if}
          {#if namedPlaces.length}
            <p class="label mt-4">Named on the page</p>
            <ul class="mt-1.5 space-y-1 text-sm">
              {#each showAllPlaces ? namedPlaces : namedPlaces.slice(0, 5) as p (p.kind + p.value)}
                <li title={p.context}><span class="text-xs text-slate-500">{placeKindLabels[p.kind] ?? p.kind}</span> {p.value}</li>
              {/each}
            </ul>
            {#if namedPlaces.length > 5 && !showAllPlaces}
              <button class="mt-1 text-xs font-medium text-sky-700 hover:underline dark:text-sky-400" onclick={() => (showAllPlaces = true)}>Show all {namedPlaces.length}</button>
            {/if}
          {/if}
        </section>
      {/if}

      {#if doc.files.length}
        <section class="card p-5">
          <h2 class="text-base font-semibold">Files <span class="font-normal text-slate-500">({doc.files.length})</span></h2>
          <ul class="mt-3 space-y-2.5 text-sm">
            {#each doc.files as f, i (i)}
              <li>
                <a href={f.url} target="_blank" rel="noopener" class="break-words">{f.label || f.url}</a>
                <p class="text-xs text-slate-500">{human(f.kind)}{f.size ? ` · ${f.size}` : ''}{f.downloaded ? ' · saved' : ''}</p>
              </li>
            {/each}
          </ul>
        </section>
      {/if}
    </aside>
  </div>
{/if}
