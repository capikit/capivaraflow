<script lang="ts">
	import { onMount } from 'svelte';
	import { ExternalLink } from '@lucide/svelte';
	import { buttonVariants } from '#lib/components/ui/button/index.js';
	import * as NativeSelect from '#lib/components/ui/native-select/index.js';
	import { api } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ProjectSummary, WorkflowSummary } from '#lib/types.js';

	// Chooses another workflow of the workspace, grouped by project.
	let { id, value, readonly = false, onchange }: { id?: string; value: string; readonly?: boolean; onchange: (v: string) => void } = $props();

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
		<NativeSelect.Root {id} class="min-w-0 flex-1" disabled={readonly} {value} onchange={(e) => onchange(e.currentTarget.value)}>
			<NativeSelect.Option value="" disabled>{t('Choose a workflow')}</NativeSelect.Option>
			{#if value && !chosen && workflows.length}<NativeSelect.Option value={value}>{t('Unknown workflow')}</NativeSelect.Option>{/if}
			{#each groups as g (g.p.id)}
				<NativeSelect.OptGroup label={g.p.name}>
					{#each g.items as w (w.id)}<NativeSelect.Option value={w.id}>{w.name}{w.publishedVersionId ? '' : ` (${t('Draft').toLowerCase()})`}</NativeSelect.Option>{/each}
				</NativeSelect.OptGroup>
			{/each}
		</NativeSelect.Root>
		{#if chosen}
			<a href="/workflow/{chosen.id}" target="_blank" rel="noopener" class={buttonVariants({ variant: 'ghost', size: 'icon-sm' })} title={t('Open')} aria-label="{t('Open')} {chosen.name}">
				<ExternalLink />
			</a>
		{/if}
	</div>
	{#if !callable}<p class="text-xs text-warning">{t('workflow.notCallable')}</p>{/if}
</div>
