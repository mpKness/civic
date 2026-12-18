<script>
  // A topic tag. href makes it a link (for example to a filtered list).
  import { topicClass } from './topics.js';
  let { topic, href = '', count = null } = $props();
</script>

{#if topic}
  {#if href}
    <a {href} class="inline-flex shrink-0 items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] leading-4 font-semibold whitespace-nowrap hover:no-underline hover:opacity-80 {topicClass[topic.key] ?? topicClass.governance}">{topic.label}{#if count !== null}<span class="opacity-70">{count}</span>{/if}</a>
  {:else}
    <span class="inline-flex shrink-0 items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] leading-4 font-semibold whitespace-nowrap {topicClass[topic.key] ?? topicClass.governance}">{topic.label}{#if count !== null}<span class="opacity-70">{count}</span>{/if}</span>
  {/if}
{/if}
