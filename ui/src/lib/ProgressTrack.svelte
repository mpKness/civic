<script>
  // Four steps: introduced, first hearing, second reading, decided. The last
  // step takes the outcome's color.
  import { stage, stageLabels } from './outcome.js';
  let { doc } = $props();
  let n = $derived(stage(doc));
  let end = $derived(doc.status === 'passed' ? 'bg-emerald-500' : doc.status === 'failed' ? 'bg-rose-500' : 'bg-slate-400');
</script>

<div class="w-full" title={stageLabels[n]}>
  <div class="flex gap-0.5" aria-hidden="true">
    {#each [1, 2, 3, 4] as i (i)}
      <span class="h-1 flex-1 rounded-full {i <= n ? (i === 4 ? end : 'bg-sky-600 dark:bg-sky-500') : 'bg-slate-200 dark:bg-slate-700'}"></span>
    {/each}
  </div>
  <p class="mt-1 text-[11px] text-slate-500 dark:text-slate-400">{stageLabels[n]}</p>
</div>
