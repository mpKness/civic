<script>
  // One dot per seat in a roll call: green yes, red no, gray absent or other.
  // groups: the API's vote groups ({value, names}); names show on hover.
  let { groups = [], size = 'md' } = $props();
  const order = { yes: 0, no: 1 };
  let seats = $derived(
    [...groups]
      .sort((a, b) => (order[a.value] ?? 2) - (order[b.value] ?? 2))
      .flatMap((g) => g.names.map((n) => ({ value: g.value, label: g.label, name: n.name }))),
  );
  const color = (v) => (v === 'yes' ? 'bg-emerald-500' : v === 'no' ? 'bg-rose-500' : 'bg-slate-300 dark:bg-slate-600');
</script>

<span class="inline-flex flex-wrap gap-1" role="img" aria-label={groups.map((g) => `${g.label}: ${g.names.length}`).join(', ')}>
  {#each seats as s, i (i)}
    <span class="{size === 'sm' ? 'size-2.5' : 'size-3.5'} rounded-full {color(s.value)}" title="{s.name}: {s.label}"></span>
  {/each}
</span>
