<script>
  // A document at one end of a link or in an issue: a link to its page here,
  // or to the source when only listed.
  let { doc, showTitle = true } = $props();
</script>

{#if doc.stored === false}
  {#if doc.url}
    <a href={doc.url} target="_blank" rel="noopener" class="font-mono">{doc.number} ↗</a>
  {:else}
    <span class="font-mono">{doc.number}</span>
  {/if}
  <span class="ml-1 rounded bg-slate-100 px-1.5 py-0.5 text-xs text-slate-600 dark:bg-slate-800 dark:text-slate-400">not crawled</span>
{:else}
  <a href={'/documents/' + encodeURIComponent(doc.number)} class="font-mono">{doc.number}</a>
{/if}
{#if showTitle && doc.title}
  <span class="text-slate-700 dark:text-slate-300">{doc.title}</span>
{/if}
