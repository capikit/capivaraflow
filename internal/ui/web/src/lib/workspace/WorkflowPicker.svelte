<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { onMount } from 'svelte';
	import { ExternalLink } from '@lucide/svelte';
	import { buttonVariants } from '#lib/components/ui/button/index.js';
	import { api } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ProjectSummary, WorkflowSummary } from '#lib/types.js';

	// Chooses another workflow of the workspace, grouped by project.
	let {
		id,
		value,
		readonly = false,
		onchange
	}: { id?: string; value: string; readonly?: boolean; onchange: (v: string) => void } = $props();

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
			.map((p) => ({
				p,
				items: workflows
					.filter((w) => w.projectId === p.id)
					.sort((a, b) => a.name.localeCompare(b.name))
			}))
			.filter((g) => g.items.length)
	);
	const chosen = $derived(workflows.find((w) => w.id === value));
	const options = $derived([
		...(value && !chosen && workflows.length ? [{ value, label: t('Unknown workflow') }] : []),
		...groups.flatMap((g) =>
			g.items.map((w) => ({
				value: w.id,
				label: w.name + (w.publishedVersionId ? '' : ` (${t('Draft').toLowerCase()})`),
				group: g.p.name
			}))
		)
	]);
	const callable = $derived(!chosen || chosen.nodeTypes.includes('trigger.called'));
</script>

<div class="grid gap-1.5">
	<div class="flex items-center gap-1.5">
		<OptionSelect
			{id}
			class="flex-1"
			disabled={readonly}
			{value}
			placeholder={t('Choose a workflow')}
			{options}
			onValueChange={(v) => onchange(v)}
		/>
		{#if chosen}
			<Tip text={t('Open')}>
				{#snippet trigger(tip)}<a
						href="/workflow/{chosen.id}"
						target="_blank"
						rel="noopener"
						class={buttonVariants({ variant: 'ghost', size: 'icon-sm' })}
						{...tip}
						aria-label="{t('Open')} {chosen.name}"
					>
						<ExternalLink />
					</a>{/snippet}
			</Tip>
		{/if}
	</div>
	{#if !callable}<p class="text-xs text-warning">{t('workflow.notCallable')}</p>{/if}
</div>
