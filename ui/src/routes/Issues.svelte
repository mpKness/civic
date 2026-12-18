<script>
  import { getJSON } from '../lib/api.js';
  import { formatDate, human } from '../lib/format.js';
  import TopicTag from '../lib/TopicTag.svelte';
  import OutcomePill from '../lib/OutcomePill.svelte';
  import { outcomeDot, shortDate } from '../lib/outcome.js';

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

  let topic = $state('');
  let topics = $derived.by(() => {
    const m = new Map();
    for (const i of issues ?? []) {
      const t = i.glance?.topic;
      if (t) m.set(t.key, { topic: t, n: (m.get(t.key)?.n ?? 0) + 1 });
    }
    return [...m.values()].sort((a, b) => b.n - a.n);
  });
  let shown = $derived((issues ?? []).filter((i) => !topic || i.glance?.topic?.key === topic));
  let active = $derived(shown.filter((i) => !i.glance?.settled));
  let settled = $derived(shown.filter((i) => i.glance?.settled));
  const docs = (i) => i.documents.filter((d) => d.status === 'approved').length;
  function headline(i) {
    const g = i.glance;
    if (!g) return null;
    if (g.next) return { key: 'next', label: `Up ${shortDate(g.next)}` };
    if (g.latest) return { key: g.latest, label: `${g.latestLabel}${g.latestDate ? ' ' + shortDate(g.latestDate) : ''}` };
    return null;
  }
</script>

{#snippet card(i)}
  {@const h = headline(i)}
  <li>
    <a href={'/issues/' + encodeURIComponent(i.slug)} class="card group flex h-full flex-col p-4 text-inherit hover:no-underline hover:ring-2 hover:ring-sky-500/40">
      <div class="flex flex-wrap items-center gap-1.5">
        <TopicTag topic={i.glance?.topic} />
        {#if h}<OutcomePill key={h.key} label={h.label} />{/if}
      </div>
      <p class="mt-2 font-semibold text-slate-800 group-hover:text-sky-700 dark:text-slate-200 dark:group-hover:text-sky-400">{i.title}</p>
      {#if i.summary}<p class="mt-1 line-clamp-2 text-sm text-slate-600 dark:text-slate-400">{i.summary}</p>{/if}
      <div class="mt-auto pt-3">
        {#if i.glance?.dots?.length}
          <div class="flex flex-wrap items-center gap-1" aria-hidden="true">
            {#each i.glance.dots as d, k (k)}<span class="size-2.5 rounded-full {outcomeDot[d.outcome] ?? outcomeDot.heard}" title="{formatDate(d.date)}: {d.outcome}"></span>{/each}
          </div>
        {/if}
        <p class="mt-1.5 text-xs text-slate-500 dark:text-slate-400">
          {docs(i)} {docs(i) === 1 ? 'document' : 'documents'}{i.glance?.meetings ? ` · ${i.glance.meetings} ${i.glance.meetings === 1 ? 'meeting' : 'meetings'}` : ''}{i.firstDate ? ` · since ${formatDate(i.firstDate)}` : ''}
        </p>
      </div>
    </a>
  </li>
{/snippet}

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
  {#if topics.length > 1}
    <div class="mt-4 flex flex-wrap gap-1.5">
      <button class="chip {topic === '' ? 'chip-on' : ''}" onclick={() => (topic = '')}>All topics</button>
      {#each topics as t (t.topic.key)}
        <button class="chip {topic === t.topic.key ? 'chip-on' : ''}" onclick={() => (topic = topic === t.topic.key ? '' : t.topic.key)}>{t.topic.label} <span class="opacity-60">{t.n}</span></button>
      {/each}
    </div>
  {/if}
  {#if active.length}
    <h2 class="label mt-6">Still moving <span class="normal-case">· {active.length}</span></h2>
    <ul class="mt-2 grid gap-3 md:grid-cols-2">
      {#each active as i (i.id)}{@render card(i)}{/each}
    </ul>
  {/if}
  {#if settled.length}
    <h2 class="label mt-6">Settled <span class="normal-case">· {settled.length}</span></h2>
    <ul class="mt-2 grid gap-3 md:grid-cols-2">
      {#each settled as i (i.id)}{@render card(i)}{/each}
    </ul>
  {/if}
  <p class="mt-4 text-xs text-slate-500 dark:text-slate-400">Each dot is a day the issue came up, colored by what happened: green passed, red failed, amber continued, blue moved on, outlined is scheduled.</p>
{/if}
