<script>
  import { getJSON } from '../lib/api.js';
  import { formatDate, human } from '../lib/format.js';
  import StatusBadge from '../lib/StatusBadge.svelte';
  import RollCall from '../lib/RollCall.svelte';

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
                  <span class="text-sm text-slate-500 dark:text-slate-400">{e.body || 'Unknown body'}{e.agendaKind ? ` · ${e.agendaKind}` : ''}</span>
                  {#if e.agendaUrl}<a class="text-xs" href={e.agendaUrl} target="_blank" rel="noopener">Agenda ↗</a>{/if}
                </div>
                <p class="mt-1 font-medium">{e.actionRaw || human(e.action)}</p>

                {#each e.motions as m, i (i)}
                  <div class="mt-3 space-y-2">
                    <p class="text-sm text-slate-700 dark:text-slate-300">{m.text}</p>
                    <p class="text-xs text-slate-500 dark:text-slate-400">
                      Moved by {m.mover?.name ?? 'not recorded'}, seconded by {m.seconder?.name ?? 'not recorded'}{m.result ? ` · ${human(m.result)}` : ''}
                    </p>
                    {#each m.rollCalls as rc, j (j)}<RollCall {rc} />{/each}
                  </div>
                {/each}
                {#each e.rollCalls as rc, j (j)}
                  <div class="mt-3"><RollCall {rc} /></div>
                {/each}
                {#if e.notes.length}
                  <ul class="mt-2 space-y-0.5 text-sm text-slate-600 dark:text-slate-400">
                    {#each e.notes as n, k (k)}<li>{n}</li>{/each}
                  </ul>
                {/if}
              </li>
            {/each}
          </ol>
        {/if}
      </section>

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
          <p class="mt-2 text-sm text-slate-500 dark:text-slate-400">None published as web entries. Check the files for testimony PDFs.</p>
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
          {#if doc.issues.length}<div><dt class="label">Issues</dt><dd class="mt-0.5">{doc.issues.join(', ')}</dd></div>{/if}
        </dl>
        {#if doc.sourceUrl}
          <a class="mt-4 block text-sm font-medium" href={doc.sourceUrl} target="_blank" rel="noopener">View on portland.gov ↗</a>
        {/if}
        {#if doc.fetchedAt}
          <p class="mt-1 text-xs text-slate-500">Fetched {new Date(doc.fetchedAt).toLocaleString()}</p>
        {/if}
      </section>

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
