<script>
  // One suggested area with approve / reject controls. Calls
  // onchange(updated) after a decision.
  import { postJSON } from './api.js';
  import { config } from './config.svelte.js';
  import { layerLabels, originLabels, areaHref } from './areas.js';

  let { area, onchange = () => {}, compact = false } = $props();

  let busy = $state(false);
  let error = $state('');

  async function decide(status) {
    busy = true;
    error = '';
    try {
      onchange(await postJSON('/api/areas/' + area.id, { status }));
    } catch (e) {
      error = e.message;
    } finally {
      busy = false;
    }
  }
</script>

<div class="text-sm">
  <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
    {#if area.status === 'approved'}
      <a href={areaHref(area)} class="font-medium">{area.label}</a>
    {:else}
      <span class="font-medium">{area.label}</span>
    {/if}
    {#if area.layer !== 'citywide'}<span class="text-xs text-slate-500">{layerLabels[area.layer] ?? area.layer}</span>{/if}
    <span class="text-xs text-slate-500">· {originLabels[area.origin] ?? area.origin}</span>
  </div>
  {#if area.evidence && compact}
    <details class="mt-1 text-xs text-slate-600 dark:text-slate-400">
      <summary class="cursor-pointer">Why</summary>
      <p class="mt-1 border-l-2 border-slate-200 pl-3 dark:border-slate-700">{area.evidence}</p>
    </details>
  {:else if area.evidence}
    <p class="mt-1 border-l-2 border-slate-200 pl-3 text-xs text-slate-600 dark:border-slate-700 dark:text-slate-400">{area.evidence}</p>
  {/if}
  {#if area.status === 'suggested' && !config.readOnly}
    <div class="mt-2 flex flex-wrap items-center gap-2">
      <button class="btn-primary py-1" onclick={() => decide('approved')} disabled={busy}>Approve</button>
      <button class="btn py-1" onclick={() => decide('rejected')} disabled={busy}>Reject</button>
      {#if error}<span class="text-xs text-rose-700 dark:text-rose-400">{error}</span>{/if}
    </div>
  {/if}
</div>
