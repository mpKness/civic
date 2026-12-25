<script>
  // Why a document is suggested for an Issue: one reason per line. A line
  // can hold a passage of page text with the search words marked.
  import Snippet from './Snippet.svelte';
  let { text = '' } = $props();
</script>

{#each text.split('\n').filter(Boolean) as line, i (i)}<Snippet text={line} class="mt-1" />{/each}
