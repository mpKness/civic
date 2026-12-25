<script>
  // The searches an Issue watches for new documents (admin only).
  import { watchLabel } from './issuesearch.js';

  // act(path, body) posts a change and shows the updated issue; true on success.
  let { issue, act, busy } = $props();

  let editing = $state(0);
  let words = $state('');
  let adding = $state(false);
  let added = $state('');

  async function save(e) {
    e.preventDefault();
    if (await act(`/api/issues/${issue.id}/searches/${editing}`, { q: words })) editing = 0;
  }
  async function add(e) {
    e.preventDefault();
    if (await act(`/api/issues/${issue.id}/add`, { documents: [], search: { q: added } })) {
      added = '';
      adding = false;
    }
  }
</script>

<section class="card p-5">
  <h2 class="text-base font-semibold">Watching for new documents</h2>
  <p class="mt-1 text-xs text-slate-500 dark:text-slate-400">
    {issue.searches?.length ? 'After each crawl, new documents matching these words are suggested here and in Review.' : 'Save search words, and new documents that match are suggested here after each crawl.'}
  </p>
  {#if issue.searches?.length}
    <ul class="mt-3 space-y-3 text-sm">
      {#each issue.searches as s (s.id)}
        <li>
          {#if editing === s.id}
            <form class="flex gap-2" onsubmit={save}>
              <label class="sr-only" for="edit-search">Search words</label>
              <input id="edit-search" class="input py-1" bind:value={words} />
              <button class="btn" disabled={busy || !words.trim()}>Save</button>
            </form>
            <button class="mt-1 text-xs text-slate-500" onclick={() => (editing = 0)}>Cancel</button>
          {:else}
            <p class="font-medium break-words">{watchLabel(s)}</p>
            <p class="mt-0.5 flex gap-3 text-xs text-slate-500">
              <button class="hover:text-sky-700" onclick={() => ((editing = s.id), (words = s.q))} disabled={busy}>Edit words</button>
              <button class="hover:text-rose-700" onclick={() => act(`/api/issues/${issue.id}/searches/${s.id}/delete`)} disabled={busy}>Turn off</button>
            </p>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
  {#if adding}
    <form class="mt-3 flex gap-2" onsubmit={add}>
      <label class="sr-only" for="add-search">Search words</label>
      <input id="add-search" class="input py-1" placeholder="shelter OR &quot;safe rest&quot;" bind:value={added} />
      <button class="btn" disabled={busy || !added.trim()}>Watch</button>
    </form>
  {:else}
    <button class="mt-3 text-sm font-medium text-sky-700 hover:underline dark:text-sky-400" onclick={() => (adding = true)}>+ Watch {issue.searches?.length ? 'another' : 'a'} search</button>
  {/if}
</section>
