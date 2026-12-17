<script lang="ts">
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import PlacePicker from './PlacePicker.svelte';

	// Moves a workflow or a table to another project and/or folder: a PATCH
	// of path with {projectId, folderId}. allowNone offers "No project".
	// projectOnly is for apps and infrastructure, which sit in a project but
	// in no folder: a POST of path/move with {projectId}.
	let {
		open = $bindable(false),
		item,
		path,
		allowNone = false,
		projectOnly = false,
		description = '',
		onmoved
	}: {
		open?: boolean;
		item: { name: string; projectId?: string; folderId?: string } | null;
		path: string;
		allowNone?: boolean;
		projectOnly?: boolean;
		description?: string;
		onmoved: () => void;
	} = $props();

	let projectId = $state('');
	let folderId = $state('');
	let busy = $state(false);

	$effect(() => {
		if (open && item) {
			projectId = item.projectId ?? '';
			folderId = item.folderId ?? '';
		}
	});

	async function move() {
		if (!item || !path) return;
		busy = true;
		try {
			if (projectOnly) await api.post(wsPath(`${path}/move`), { projectId });
			else await api.patch(wsPath(path), { projectId, folderId });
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
			<Dialog.Title>{t('Move "{name}"', { name: item?.name ?? '' })}</Dialog.Title>
			{#if description}<Dialog.Description>{description}</Dialog.Description>{/if}
		</Dialog.Header>
		<!-- The content mounts on each opening, so the picker loads fresh projects. -->
		<Field.FieldGroup>
			<PlacePicker bind:projectId bind:folderId allowNone={allowNone || projectOnly} folders={!projectOnly} idPrefix="move" />
		</Field.FieldGroup>
		<Dialog.Footer>
			<Button variant="outline" onclick={() => (open = false)}>{t('Cancel')}</Button>
			<Button onclick={move} disabled={busy}>{t('Move')}</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
