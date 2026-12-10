<script>
  // One link with approve / reject controls. Calls onchange(updated) after a
  // decision, or onchange(null) when the link should disappear from a list.
  import { untrack } from 'svelte';
  import { postJSON } from './api.js';
  import { config } from './config.svelte.js';
  import { kindLabels, linkFrom, verb } from './links.js';
  import DocRef from './DocRef.svelte';

  let { link, from = null, onchange = () => {} } = $props();

  let kind = $state(untrack(() => link.kind)); // starts at the suggested type
  let busy = $state(false);
  let error = $state('');

  let view = $derived(from ? linkFrom(link, from) : { verb: verb(link.kind), other: link.to });

  async function decide(status) {
    busy = true;
    error = '';
    try {
      const updated = await postJSON('/api/links/' + link.id, { status, kind: status === 'approved' ? kind : undefined });
      onchange(updated);
    } catch (e) {
      error = e.message;
    } finally {
      busy = false;
    }
  }
</script>

<div class="text-sm">
  <p class="leading-relaxed">
    {#if !from}<DocRef doc={link.from} /> <span class="text-slate-500">{view.verb}</span>{:else}<span class="text-slate-500">{view.verb[0].toUpperCase() + view.verb.slice(1)}</span>{/if}
    <DocRef doc={view.other} />
  </p>
  {#if link.evidence}
    <p class="mt-1 border-l-2 border-slate-200 pl-3 text-xs text-slate-600 dark:border-slate-700 dark:text-slate-400">{link.evidence}</p>
  {/if}
  {#if link.status === 'suggested' && !config.readOnly}
    <div class="mt-2 flex flex-wrap items-center gap-2">
      <label class="sr-only" for="kind-{link.id}">Link type</label>
      <select id="kind-{link.id}" class="input w-auto py-1" bind:value={kind} disabled={busy}>
        {#each Object.entries(kindLabels) as [k, label] (k)}
          <option value={k}>{label}</option>
        {/each}
      </select>
      <button class="btn-primary" onclick={() => decide('approved')} disabled={busy}>Approve</button>
      <button class="btn" onclick={() => decide('rejected')} disabled={busy}>Reject</button>
      {#if error}<span class="text-xs text-rose-700 dark:text-rose-400">{error}</span>{/if}
    </div>
  {:else if link.status === 'suggested'}
    <p class="mt-1 text-xs text-slate-500">Suggested, not yet reviewed.</p>
  {/if}
</div>
