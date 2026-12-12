<script lang="ts">
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as NativeSelect from '#lib/components/ui/native-select/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ProjectSummary, ProjectView, WorkflowSummary } from '#lib/types.js';
	import { flatTree } from './folders.js';

	// Moves a workflow to another project and/or folder.
	let { open = $bindable(false), workflow, onmoved }: { open?: boolean; workflow: WorkflowSummary | null; onmoved: () => void } = $props();

	let projects = $state<ProjectSummary[]>([]);
	let view = $state<ProjectView | null>(null);
	let projectId = $state('');
	let folderId = $state('');
	let busy = $state(false);

	$effect(() => {
		if (open && workflow) {
			projectId = workflow.projectId;
			folderId = workflow.folderId;
			api.get<ProjectSummary[]>(wsPath('/projects')).then((p) => (projects = p));
		}
	});
	$effect(() => {
		const id = projectId;
		if (!open || !id) return;
		api.get<ProjectView>(wsPath(`/projects/${id}`)).then((v) => {
			if (projectId === id) view = v;
		});
	});

	function pickProject(id: string) {
		projectId = id;
		folderId = '';
	}

	async function move() {
		if (!workflow) return;
		busy = true;
		try {
			await api.patch(wsPath(`/workflows/${workflow.id}`), { projectId, folderId });
			toast.success(t('Moved'));
			open = false;
			onmoved();
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		} finally {
			busy = false;
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-md">
		<Dialog.Header>
			<Dialog.Title>{t('Move "{name}"', { name: workflow?.name ?? '' })}</Dialog.Title>
		</Dialog.Header>
		<div class="grid gap-4">
			<label class="grid gap-1.5 text-sm font-medium">
				{t('Project')}
				<NativeSelect.Root class="w-full" value={projectId} onchange={(e) => pickProject(e.currentTarget.value)}>
					{#each projects as p (p.id)}<NativeSelect.Option value={p.id}>{p.name}</NativeSelect.Option>{/each}
				</NativeSelect.Root>
			</label>
			<label class="grid gap-1.5 text-sm font-medium">
				{t('Folder')}
				<NativeSelect.Root class="w-full" bind:value={folderId}>
					<NativeSelect.Option value="">{t('Project root')}</NativeSelect.Option>
					{#each flatTree(view?.project.id === projectId ? view.folders : []) as { folder, depth } (folder.id)}
						<NativeSelect.Option value={folder.id}>{' '.repeat(depth)}{folder.name}</NativeSelect.Option>
					{/each}
				</NativeSelect.Root>
			</label>
		</div>
		<Dialog.Footer>
			<Button variant="outline" onclick={() => (open = false)}>{t('Cancel')}</Button>
			<Button onclick={move} disabled={busy}>{t('Move')}</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
