<script>
  // Documents suggested for Issues that are already approved, grouped by
  // Issue. Nothing joins an Issue until it is added here or on its page.
  import { postJSON } from './api.js';
  import { config } from './config.svelte.js';
  import DocRef from './DocRef.svelte';
  import Evidence from './Evidence.svelte';

  // issues: from /api/issue-additions; ondone(issueId, number) after a decision.
  let { issues, ondone } = $props();
  let busy = $state({});
  let errors = $state({});

  async function decide(issue, docs, status) {
    busy[issue.id] = true;
    errors[issue.id] = '';
    try {
      for (const d of docs) {
        await postJSON(`/api/issues/${issue.id}/documents`, { number: d.number, status });
        ondone(issue.id, d.number);
      }
    } catch (e) {
      errors[issue.id] = e.message;
    } finally {
      busy[issue.id] = false;
    }
  }
</script>

<ul class="mt-3 space-y-4">
  {#each issues as issue (issue.id)}
    <li class="card p-5">
      <p class="label">For the Issue</p>
      <a href={'/issues/' + encodeURIComponent(issue.slug)} class="mt-0.5 block font-semibold">{issue.title}</a>
      <ul class="mt-3 divide-y divide-slate-100 dark:divide-slate-800">
        {#each issue.documents as d (d.number)}
          <li class="py-3 text-sm sm:flex sm:items-start sm:justify-between sm:gap-4">
            <div class="min-w-0">
              <DocRef doc={{ ...d, stored: true }} />
              <Evidence text={d.evidence} />
            </div>
            {#if !config.readOnly}
              <div class="mt-2 flex shrink-0 gap-2 sm:mt-0">
                <button class="btn-primary" onclick={() => decide(issue, [d], 'approved')} disabled={busy[issue.id]}>Add</button>
                <button class="btn" onclick={() => decide(issue, [d], 'rejected')} disabled={busy[issue.id]}>Not part of it</button>
              </div>
            {/if}
          </li>
        {/each}
      </ul>
      {#if !config.readOnly && issue.documents.length > 1}
        <button class="btn mt-2" onclick={() => decide(issue, [...issue.documents], 'rejected')} disabled={busy[issue.id]}>None of these {issue.documents.length} belong</button>
      {/if}
      {#if errors[issue.id]}<p class="mt-2 text-xs text-rose-700 dark:text-rose-400">{errors[issue.id]}</p>{/if}
    </li>
  {/each}
</ul>
