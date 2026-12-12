<script lang="ts">
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';

	// A small dialog that asks for a name (and optionally a description):
	// creating or renaming projects and folders.
	let {
		open = $bindable(false),
		title,
		action,
		name = '',
		description,
		onsubmit
	}: {
		open?: boolean;
		title: string;
		action: string;
		name?: string;
		description?: string;
		onsubmit: (name: string, description: string) => Promise<void> | void;
	} = $props();

	let value = $state('');
	let desc = $state('');
	let busy = $state(false);
	$effect(() => {
		if (open) {
			value = name;
			desc = description ?? '';
		}
	});

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		if (!value.trim()) return;
		busy = true;
		try {
			await onsubmit(value.trim(), desc.trim());
			open = false;
		} finally {
			busy = false;
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-md">
		<form onsubmit={submit} class="grid gap-4">
			<Dialog.Header><Dialog.Title>{title}</Dialog.Title></Dialog.Header>
			<label class="grid gap-1.5 text-sm font-medium">
				{t('Name')}
				<Input bind:value autofocus maxlength={200} />
			</label>
			{#if description !== undefined}
				<label class="grid gap-1.5 text-sm font-medium">
					{t('Description')}
					<Input bind:value={desc} placeholder={t('project.description.placeholder')} />
				</label>
			{/if}
			<Dialog.Footer>
				<Button variant="outline" type="button" onclick={() => (open = false)}>{t('Cancel')}</Button>
				<Button type="submit" disabled={busy || !value.trim()}>{action}</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
