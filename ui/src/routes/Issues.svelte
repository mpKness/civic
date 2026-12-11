<script>
  import { getJSON } from '../lib/api.js';
  import { formatDate, human } from '../lib/format.js';

  document.title = 'Issues · civic';

  let issues = $state(null);
  let suggested = $state(0);
  let error = $state(null);

  // The admin also gets suggested issues; everyone else approved ones.
  getJSON('/api/issues')
    .then((d) => {
      issues = d.issues.filter((i) => i.status === 'approved');
      suggested = d.issues.length - issues.length;
    })
    .catch((e) => (error = e));
</script>

<div class="flex flex-wrap items-baseline justify-between gap-2">
  <h1 class="text-2xl font-semibold tracking-tight">Issues</h1>
  {#if suggested}
    <a href="/review" class="text-sm font-medium">{suggested} suggested {suggested === 1 ? 'issue' : 'issues'} to review →</a>
  {/if}
</div>
<p class="mt-1 max-w-2xl text-sm text-slate-600 dark:text-slate-400">Documents grouped by the matter they deal with, newest activity first.</p>

{#if error}
  <p class="mt-4 text-rose-700 dark:text-rose-400">Couldn't load issues: {error.message}</p>
{:else if !issues}
  <div class="mt-4 h-40 animate-pulse rounded-xl bg-slate-200 dark:bg-slate-800"></div>
{:else if issues.length === 0}
  <div class="card mt-4 p-8 text-center text-sm text-slate-600 dark:text-slate-400">
    No approved issues yet.{#if suggested} <a href="/review">Review the suggestions</a>.{/if}
  </div>
{:else}
  <ul class="card mt-4 divide-y divide-slate-100 dark:divide-slate-800">
    {#each issues as i (i.id)}
      <li class="px-5 py-4">
        <div class="flex flex-wrap items-baseline justify-between gap-2">
          <a href={'/issues/' + encodeURIComponent(i.slug)} class="font-semibold">{i.title}</a>
          {#if i.firstDate}<span class="text-xs text-slate-500">{formatDate(i.firstDate)} to {formatDate(i.lastDate)}</span>{/if}
        </div>
        {#if i.summary}<p class="mt-1 text-sm text-slate-600 dark:text-slate-400">{i.summary}</p>{/if}
        <p class="mt-1 text-xs text-slate-500">
          {i.documents.filter((d) => d.status === 'approved').length} documents: {i.documents
            .filter((d) => d.status === 'approved')
            .map((d) => `${d.number} (${human(d.docType)})`)
            .join(', ')}
        </p>
      </li>
    {/each}
  </ul>
{/if}
