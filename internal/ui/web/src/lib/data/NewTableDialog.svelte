<script lang="ts">
	import { FileSpreadsheet, Plus, Trash2, X } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import PlacePicker from '#lib/workspace/PlacePicker.svelte';
	import { newProjectId } from '#lib/workspace/scope.svelte.js';
	import { api } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ColumnType, DataColumn, DataTable } from '#lib/types.js';
	import { slug } from './conditions.js';
	import { sendCSV } from './csv.js';

	// A new table: its columns written here, or taken from a file with its rows.
	let { open = $bindable(false), taken, onmade }: { open?: boolean; taken: string[]; onmade: (name: string) => Promise<void> } = $props();

	const types: ColumnType[] = ['text', 'number', 'boolean', 'date', 'json'];
	let name = $state('');
	let columns = $state<DataColumn[]>([{ name: '', type: 'text' }]);
	let file = $state<File | null>(null);
	let chooser = $state<HTMLInputElement>();
	let error = $state('');
	let saving = $state(false);
	let projectId = $state('');
	let folderId = $state('');
	// It goes into the project shown, if one is.
	$effect(() => {
		if (!open) return;
		projectId = newProjectId();
		folderId = '';
		error = '';
		file = null;
	});

	function chosen() {
		file = chooser?.files?.[0] ?? null;
		if (chooser) chooser.value = ''; // the same file may be chosen again
		if (file && !name.trim()) name = slug(file.name.replace(/\.[^.]*$/, ''));
	}
	async function create(e: SubmitEvent) {
		e.preventDefault();
		if (saving) return;
		error = '';
		saving = true;
		try {
			let made = slug(name);
			if (file) {
				// A file goes into a table that exists too: here it makes one.
				if (taken.includes(made)) throw new Error(t('data.new.taken', { name: made }));
				if (!made) throw new Error(t('data.new.unnamed'));
				toast.success(t('{n} rows imported', { n: await sendCSV(made, file, { projectId, folderId }) }));
			} else {
				const listed = columns.filter((c) => c.name.trim()).map((c) => ({ name: slug(c.name), type: c.type }));
				made = (await api.post<DataTable>(wsPath('/tables'), { name, projectId, folderId, columns: listed })).name;
			}
			open = false;
			name = '';
			columns = [{ name: '', type: 'text' }];
			await onmade(made);
		} catch (err) {
			error = err instanceof Error ? err.message : String(err);
		}
		saving = false;
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
		<Dialog.Header>
			<Dialog.Title>{t('New table')}</Dialog.Title>
			<Dialog.Description>{t('data.new.body')}</Dialog.Description>
		</Dialog.Header>
		<form onsubmit={create}>
			<Field.FieldGroup>
				<Field.Field>
					<Field.FieldLabel for="table-name">{t('Name')}</Field.FieldLabel>
					<Input id="table-name" bind:value={name} placeholder={t('table.example')} required autocomplete="off" />
					{#if name && slug(name) !== name}<Field.FieldDescription class="font-mono">{slug(name)}</Field.FieldDescription>{/if}
				</Field.Field>
				<PlacePicker bind:projectId bind:folderId allowNone idPrefix="new-table" />
				<Field.FieldSet>
					<Field.FieldLegend variant="label">{t('Columns')}</Field.FieldLegend>
					<input bind:this={chooser} type="file" accept=".csv,text/csv" class="hidden" onchange={chosen} aria-label={t('data.new.file')} />
					{#if file}
						<div class="flex items-center gap-3 rounded-md border px-3 py-2">
							<FileSpreadsheet class="size-5 shrink-0 text-muted-foreground" />
							<div class="min-w-0 flex-1">
								<p class="truncate text-sm font-medium">{file.name}</p>
								<p class="text-xs text-muted-foreground">{t('data.new.file.d')}</p>
							</div>
							<Button type="button" size="icon-sm" variant="ghost" class="max-sm:size-10" onclick={() => (file = null)} aria-label={t('data.new.file.remove')}><X /></Button>
						</div>
					{:else}
						{#each columns as c, i (i)}
							<Field.Field orientation="horizontal">
								<Input class="min-w-0 flex-1" bind:value={c.name} placeholder={t('column name')} aria-label={t('column name')} />
								<OptionSelect
									class="w-32 shrink-0"
									bind:value={c.type}
									aria-label={t('Type')}
									options={types.map((ty) => ({ value: ty, label: t('coltype.' + ty) }))}
								/>
								<Button type="button" size="icon-sm" variant="ghost" class="max-sm:size-10" onclick={() => columns.splice(i, 1)} aria-label={t('Remove')}><Trash2 /></Button>
							</Field.Field>
						{/each}
						<div class="flex flex-wrap gap-2">
							<Button type="button" size="sm" variant="ghost" class="max-sm:h-10" onclick={() => columns.push({ name: '', type: 'text' })}>
								<Plus data-icon="inline-start" />{t('Add column')}
							</Button>
							<Button type="button" size="sm" variant="ghost" class="max-sm:h-10" onclick={() => chooser?.click()}>
								<FileSpreadsheet data-icon="inline-start" />{t('data.new.file')}
							</Button>
						</div>
					{/if}
				</Field.FieldSet>
				{#if error}<Field.FieldError>{error}</Field.FieldError>{/if}
				<Dialog.Footer class="max-sm:*:h-10">
					<Button variant="outline" type="button" onclick={() => (open = false)}>{t('Cancel')}</Button>
					<Button type="submit" disabled={saving}>{#if saving}<Spinner data-icon="inline-start" />{/if}{t('Create table')}</Button>
				</Dialog.Footer>
			</Field.FieldGroup>
		</form>
	</Dialog.Content>
</Dialog.Root>
