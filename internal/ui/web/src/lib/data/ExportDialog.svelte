<script lang="ts">
	import { Download } from '@lucide/svelte';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as RadioGroup from '#lib/components/ui/radio-group/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { i18n, t } from '#lib/i18n/index.svelte.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { timezone } from './days.js';

	// The rows of a table as a file: the one a spreadsheet program of the
	// person's country opens in columns, or the plain one other programs read.
	let { open = $bindable(false), table }: { open?: boolean; table: string } = $props();

	const last = typeof localStorage === 'undefined' ? null : localStorage.getItem('data.separator');
	let use = $state<'sheet' | 'plain'>('sheet');
	let separator = $state(last ?? (i18n.locale === 'en' ? 'comma' : 'semicolon'));

	function save(e: SubmitEvent) {
		e.preventDefault();
		if (use === 'sheet') localStorage.setItem('data.separator', separator);
		const q = use === 'sheet' ? '?' + new URLSearchParams({ separator, bom: '1', tz: timezone() }) : '';
		location.href = '/api/v1' + wsPath(`/tables/${table}/export.csv${q}`);
		open = false;
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-md">
		<Dialog.Header>
			<Dialog.Title>{t('Export CSV')}</Dialog.Title>
			<Dialog.Description>{t('data.export.body')}</Dialog.Description>
		</Dialog.Header>
		<form onsubmit={save}>
			<Field.Group>
				<RadioGroup.Root bind:value={use} aria-label={t('data.export.for')}>
					<Field.Field orientation="horizontal">
						<RadioGroup.Item id="export-sheet" value="sheet" />
						<Field.Content>
							<Field.Label for="export-sheet">{t('data.export.sheet')}</Field.Label>
							<Field.Description>{t('data.export.sheet.d')}</Field.Description>
						</Field.Content>
					</Field.Field>
					<Field.Field orientation="horizontal">
						<RadioGroup.Item id="export-plain" value="plain" />
						<Field.Content>
							<Field.Label for="export-plain">{t('data.export.plain')}</Field.Label>
							<Field.Description>{t('data.export.plain.d')}</Field.Description>
						</Field.Content>
					</Field.Field>
				</RadioGroup.Root>
				{#if use === 'sheet'}
					<Field.Field>
						<Field.Label for="export-separator">{t('data.export.separator')}</Field.Label>
						<OptionSelect
							id="export-separator"
							class="max-sm:data-[size=default]:h-10"
							bind:value={separator}
							options={['semicolon', 'comma', 'tab'].map((v) => ({ value: v, label: t('data.separator.' + v) }))}
						/>
						<Field.Description>{t('data.export.separator.d')}</Field.Description>
					</Field.Field>
				{/if}
				<Dialog.Footer class="max-sm:*:h-10">
					<Button variant="outline" type="button" onclick={() => (open = false)}>{t('Cancel')}</Button>
					<Button type="submit"><Download data-icon="inline-start" />{t('Download')}</Button>
				</Dialog.Footer>
			</Field.Group>
		</form>
	</Dialog.Content>
</Dialog.Root>
