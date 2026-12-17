<script lang="ts">
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import * as Field from '#lib/components/ui/field/index.js';
	import { api } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ProjectSummary, ProjectView } from '#lib/types.js';
	import { flatTree } from './folders.js';

	// Where something sits: a project of the workspace and a folder of it.
	// With allowNone, "No project" is a choice too (tables, apps and
	// infrastructure may sit in none); folders false asks for the project only.
	let {
		projectId = $bindable(''),
		folderId = $bindable(''),
		allowNone = false,
		folders = true,
		idPrefix = 'place'
	}: { projectId?: string; folderId?: string; allowNone?: boolean; folders?: boolean; idPrefix?: string } = $props();

	let projects = $state<ProjectSummary[]>([]);
	let view = $state<ProjectView | null>(null);

	$effect(() => {
		api.get<ProjectSummary[]>(wsPath('/projects')).then((p) => (projects = p));
	});
	$effect(() => {
		const id = projectId;
		if (!id || !folders) {
			view = null;
			return;
		}
		api.get<ProjectView>(wsPath(`/projects/${id}`)).then((v) => {
			if (projectId === id) view = v;
		});
	});

	function pickProject(id: string) {
		projectId = id;
		folderId = '';
	}
</script>

<Field.Field>
	<Field.FieldLabel for="{idPrefix}-project">{t('Project')}</Field.FieldLabel>
	<OptionSelect
		id="{idPrefix}-project"
		value={projectId}
		options={[
			...(allowNone ? [{ value: '', label: t('No project') }] : []),
			...projects.map((p) => ({ value: p.id, label: p.name }))
		]}
		onValueChange={pickProject}
	/>
</Field.Field>
{#if projectId && folders}
	<Field.Field>
		<Field.FieldLabel for="{idPrefix}-folder">{t('Folder')}</Field.FieldLabel>
		<OptionSelect
			id="{idPrefix}-folder"
			bind:value={folderId}
			options={[
				{ value: '', label: t('Project root') },
				...flatTree(view?.project.id === projectId ? view.folders : []).map(({ folder, depth }) => ({
					value: folder.id,
					label: ' '.repeat(depth) + folder.name
				}))
			]}
		/>
	</Field.Field>
{/if}
