<script>
  // A colored outcome word, such as "Passed 10–2" or "Up Dec 17".
  import { outcomeClass } from './outcome.js';
  let { key = 'heard', label = '', title = '' } = $props();
</script>

<span class="inline-flex shrink-0 items-center rounded-full px-2 py-0.5 text-xs font-semibold whitespace-nowrap {outcomeClass[key] ?? outcomeClass.heard}" title={title || undefined}>{label}</span>
