<script>
  import { getJSON } from '../lib/api.js';
  import { formatDate, human } from '../lib/format.js';
  import StatusBadge from '../lib/StatusBadge.svelte';
  import EventDetail from '../lib/EventDetail.svelte';

  let { date, body } = $props();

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
    return e.motions.length > 0 || e.rollCalls.length > 0 || e.notes.length > 0;
  }

  // Consecutive items of the same agenda section share a heading.
  let sections = $derived.by(() => {
    if (!m) return [];
    const out = [];
    m.agenda.forEach((it, i) => {
      const k = it.event.agendaKind || 'Agenda';
      if (out.length && out.at(-1).kind === k) out.at(-1).items.push([i, it]);
      else out.push({ kind: k, items: [[i, it]] });
    });
    return out;
  });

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
      <p class="text-sm font-medium text-slate-600 dark:text-slate-400">{formatDate(m.date)}</p>
      <h1 class="mt-0.5 text-2xl font-semibold tracking-tight">{m.body}</h1>
      <p class="mt-1 text-sm text-slate-600 dark:text-slate-400">
        {m.items} {m.items === 1 ? 'document' : 'documents'} heard{m.rollCalls ? ` · ${m.rollCalls} roll ${m.rollCalls === 1 ? 'call' : 'calls'}` : ''}
        {#if m.agendaUrl}· <a href={m.agendaUrl} target="_blank" rel="noopener">Agenda on portland.gov ↗</a>{/if}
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

  {#each sections as s, si (si)}
    <section class="mt-5">
      <h2 class="label">{s.kind}</h2>
      <ol class="card mt-2 divide-y divide-slate-100 dark:divide-slate-800">
        {#each s.items as [i, it] (i)}
          <li class="px-4 py-3.5">
            <div class="flex flex-col gap-2 sm:flex-row sm:items-start sm:gap-4">
              <div class="flex shrink-0 items-center gap-2 sm:w-28 sm:flex-col sm:items-start sm:gap-1">
                <a href="/documents/{encodeURIComponent(it.document)}" class="font-mono text-sm font-medium">{it.document}</a>
                <span class="text-xs text-slate-500 dark:text-slate-400">{human(it.docType)}</span>
              </div>
              <div class="min-w-0 flex-1">
                <a href="/documents/{encodeURIComponent(it.document)}" class="line-clamp-2 text-sm font-medium text-slate-800 dark:text-slate-200">{it.shortTitle || it.title}</a>
                <p class="mt-1 text-sm">
                  <span class="font-medium">{it.event.actionRaw || human(it.event.action) || 'No action recorded'}</span>
                  {#if hasDetail(it.event)}
                    <button class="ml-2 text-xs font-medium text-sky-700 hover:underline dark:text-sky-400" aria-expanded={!!open[i]} onclick={() => (open[i] = !open[i])}>
                      {open[i] ? 'Hide' : 'Show'} {[it.event.motions.length && `${it.event.motions.length} ${it.event.motions.length === 1 ? 'motion' : 'motions'}`, (it.event.rollCalls.length + it.event.motions.reduce((n, x) => n + x.rollCalls.length, 0)) && 'votes'].filter(Boolean).join(' and ') || 'notes'}
                    </button>
                  {/if}
                </p>
                {#if open[i]}<EventDetail e={it.event} />{/if}
              </div>
              <StatusBadge status={it.status} text={it.statusRaw} />
            </div>
          </li>
        {/each}
      </ol>
    </section>
  {/each}
  <p class="mt-3 text-xs text-slate-500 dark:text-slate-400">Items are grouped by agenda section and ordered by document number within each; the agenda's own item order isn't recorded.</p>
{/if}
