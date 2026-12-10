<script>
  // A name as the source wrote it. Names that matched someone in the roster
  // link to their councilor page; names that matched no one are marked.
  let { n } = $props();
</script>

{#if n.slug}<a href="/councilors/{n.slug}" class="text-inherit underline decoration-slate-300 underline-offset-2 hover:text-sky-700 hover:decoration-sky-500 dark:decoration-slate-600 dark:hover:text-sky-400">{n.name}</a>{:else}<span title={n.unresolved ? 'This name matched no one in the roster' : undefined} class={n.unresolved ? 'underline decoration-amber-500 decoration-dotted' : ''}>{n.name}</span>{/if}
