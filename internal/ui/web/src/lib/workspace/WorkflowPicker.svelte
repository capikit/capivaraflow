<script lang="ts">
	import { onMount } from 'svelte';
	import { ExternalLink } from '@lucide/svelte';
	import { api } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ProjectSummary, WorkflowSummary } from '#lib/types.js';

	// Chooses another workflow of the workspace, grouped by project.
	let { id, value, readonly = false, class: cls = '', onchange }: { id?: string; value: string; readonly?: boolean; class?: string; onchange: (v: string) => void } = $props();

	let projects = $state<ProjectSummary[]>([]);
	let workflows = $state<WorkflowSummary[]>([]);
	onMount(async () => {
		[projects, workflows] = await Promise.all([
			api.get<ProjectSummary[]>(wsPath('/projects')),
			api.get<WorkflowSummary[]>(wsPath('/workflows'))
		]);
	});
	const groups = $derived(
		projects
			.map((p) => ({ p, items: workflows.filter((w) => w.projectId === p.id).sort((a, b) => a.name.localeCompare(b.name)) }))
			.filter((g) => g.items.length)
	);
	const chosen = $derived(workflows.find((w) => w.id === value));
	const callable = $derived(!chosen || chosen.nodeTypes.includes('trigger.called'));
</script>

<div class="grid gap-1.5">
	<div class="flex items-center gap-1.5">
		<select {id} class="{cls} min-w-0 flex-1 pr-8" disabled={readonly} {value} onchange={(e) => onchange(e.currentTarget.value)}>
			<option value="" disabled>{t('Choose a workflow')}</option>
			{#if value && !chosen && workflows.length}<option value={value}>{t('Unknown workflow')}</option>{/if}
			{#each groups as g (g.p.id)}
				<optgroup label={g.p.name}>
					{#each g.items as w (w.id)}<option value={w.id}>{w.name}{w.publishedVersionId ? '' : ` (${t('Draft').toLowerCase()})`}</option>{/each}
				</optgroup>
			{/each}
		</select>
		{#if chosen}
			<a href="/workflow/{chosen.id}" target="_blank" rel="noopener" class="grid size-8 shrink-0 place-items-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground" title={t('Open')} aria-label="{t('Open')} {chosen.name}">
				<ExternalLink class="size-4" />
			</a>
		{/if}
	</div>
	{#if !callable}<p class="text-xs text-warning">{t('workflow.notCallable')}</p>{/if}
</div>
