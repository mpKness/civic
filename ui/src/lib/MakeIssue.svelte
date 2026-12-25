<script>
  // The bar shown while the admin picks search results for an Issue: how
  // many are picked, then a short form to start a new Issue or add to one,
  // and to keep watching the search for new documents.
  import { getJSON, postJSON } from './api.js';
  import { navigate } from './router.svelte.js';
  import { watchLabel } from './issuesearch.js';

  // picked: document numbers; shown: every result on the page, so the ones
  // left unticked are not suggested for this Issue later;
  // search: { q, topic, topicLabel, type, area, council }
  let { picked, shown, search, oncancel } = $props();

  let step = $state('pick');
  let mode = $state('new');
  let title = $state('');
  let into = $state('');
  let watch = $state(true);
  let issues = $state(null);
  let busy = $state(false);
  let error = $state('');

  function next() {
    // Start the title from the search words, without the search syntax.
    if (!title) {
      const t = search.q.replace(/(^|\s)-("[^"]*"|\S+)/g, ' ').replace(/"/g, '').replace(/\sOR\s/g, ' or ').replace(/\s+/g, ' ').trim();
      title = t ? t[0].toUpperCase() + t.slice(1) : '';
    }
    issues ??
      getJSON('/api/issue-titles')
        .then((r) => (issues = r.issues))
        .catch(() => (issues = []));
    step = 'form';
  }

  async function submit(e) {
    e.preventDefault();
    busy = true;
    error = '';
    const { q, topic, type, area, council } = search;
    const body = { documents: picked, leftOut: shown.filter((n) => !picked.includes(n)) };
    if (watch) body.search = { q, topic, type, area, council };
    try {
      const res = mode === 'new' ? await postJSON('/api/issues', { title, ...body }) : await postJSON(`/api/issues/${into}/add`, body);
      navigate('/issues/' + encodeURIComponent(res.slug));
    } catch (err) {
      error = err.message;
      busy = false;
    }
  }

  let ready = $derived(picked.length > 0 && (mode === 'new' ? title.trim() !== '' : into !== ''));
  const count = $derived(`${picked.length} ${picked.length === 1 ? 'document' : 'documents'}`);
</script>

<section class="card sticky bottom-3 z-20 mt-5 p-4 shadow-lg" aria-label="Make an Issue">
  {#if step === 'pick'}
    <div class="flex flex-wrap items-center gap-3">
      <p class="min-w-0 flex-1 text-sm" aria-live="polite">
        {#if picked.length}<span class="font-semibold">{count} picked</span>{:else}Tick the documents that belong in the Issue.{/if}
      </p>
      <button class="btn" onclick={oncancel}>Cancel</button>
      <button class="btn-primary" onclick={next} disabled={!picked.length}>Next</button>
    </div>
  {:else}
    <form class="space-y-3" onsubmit={submit}>
      {#if issues?.length}
        <div class="flex flex-wrap gap-1.5" role="group" aria-label="Where the documents go">
          <button type="button" class="chip {mode === 'new' ? 'chip-on' : ''}" aria-pressed={mode === 'new'} onclick={() => (mode = 'new')}>New Issue</button>
          <button type="button" class="chip {mode === 'add' ? 'chip-on' : ''}" aria-pressed={mode === 'add'} onclick={() => (mode = 'add')}>Add to an Issue</button>
        </div>
      {/if}
      {#if mode === 'new'}
        <label class="block"><span class="label">Title</span><input class="input mt-1 font-semibold" bind:value={title} /></label>
      {:else}
        <label class="block">
          <span class="label">Issue</span>
          <select class="input mt-1" bind:value={into}>
            <option value="">Pick an Issue</option>
            {#each issues as i (i.id)}<option value={i.id}>{i.title}</option>{/each}
          </select>
        </label>
      {/if}
      <label class="flex items-start gap-2.5 text-sm">
        <input type="checkbox" class="mt-0.5 size-4" bind:checked={watch} />
        <span>
          <span class="font-medium">Suggest new matches after each crawl</span>
          <span class="block text-xs text-slate-500 dark:text-slate-400">Watches for {watchLabel(search)}. New documents wait in Review until you add them. Dates and status filters aren't kept.</span>
        </span>
      </label>
      {#if error}<p class="text-sm text-rose-700 dark:text-rose-400" role="alert">{error}</p>{/if}
      <div class="flex flex-wrap items-center gap-2 pt-1">
        <button class="btn-primary" disabled={busy || !ready}>{mode === 'new' ? `Create with ${count}` : `Add ${count}`}</button>
        <button type="button" class="btn" onclick={() => (step = 'pick')} disabled={busy}>Back</button>
        {#if mode === 'new'}<span class="text-xs text-slate-500 dark:text-slate-400">Visitors can see it right away.</span>{/if}
      </div>
    </form>
  {/if}
</section>
