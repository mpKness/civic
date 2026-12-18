<script>
  // A councilor's headshot, or their initials on their district's color.
  import { districtBg } from './districts.js';
  let { name = '', photo = '', district = '', size = 'md', faded = false, ring = false } = $props();
  const sizes = { xs: 'size-6 text-[10px]', sm: 'size-8 text-xs', md: 'size-10 text-sm', lg: 'size-16 text-xl', xl: 'size-20 text-2xl' };
  let initials = $derived.by(() => {
    const words = name.replace(/^(Mayor|Councilor|Council President|President)\s+/i, '').trim().split(/\s+/).filter(Boolean);
    if (!words.length) return '';
    const first = words[0][0], last = words.length > 1 ? words[words.length - 1][0] : '';
    return (first + last).toUpperCase();
  });
  let failed = $state(false);
</script>

<span
  class="relative inline-flex shrink-0 items-center justify-center overflow-hidden rounded-full font-semibold text-white {sizes[size] ?? sizes.md} {photo && !failed ? 'bg-slate-200 dark:bg-slate-700' : districtBg(district)} {faded ? 'opacity-35 grayscale' : ''} {ring ? 'ring-2 ring-white dark:ring-slate-900' : ''}"
  title={name}
>
  {#if photo && !failed}
    <img src={photo} alt="" class="size-full object-cover" loading="lazy" onerror={() => (failed = true)} />
  {:else}
    <span aria-hidden="true">{initials}</span>
  {/if}
  <span class="sr-only">{name}</span>
</span>
