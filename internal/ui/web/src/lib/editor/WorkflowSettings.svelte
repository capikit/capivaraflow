<script lang="ts">
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { Workflow, WorkflowSummary } from '#lib/types.js';

	// A workflow's settings apart from its steps: its description and the
	// error workflow called when one of its runs fails. Same fields as the
	// REST API (PATCH /workflows/{id}) and the YAML file (settings:).
	let {
		open = $bindable(false),
		wf,
		readonly = false
	}: { open?: boolean; wf: Workflow; readonly?: boolean } = $props();

	const NONE = '-';
	let description = $state('');
	let errorWorkflow = $state(NONE);
	let others = $state<WorkflowSummary[]>([]);
	let busy = $state(false);

	$effect(() => {
		if (!open) return;
		description = wf.description ?? '';
		errorWorkflow = wf.errorWorkflowId || NONE;
		api
			.get<WorkflowSummary[]>(wsPath('/workflows'))
			.then((list) => (others = list.filter((w) => w.id !== wf.id)))
			.catch(() => (others = []));
	});

	const options = $derived([
		{ value: NONE, label: t('wf.errorWorkflow.none') },
		...others.map((w) => ({ value: w.id, label: w.name }))
	]);

	async function save(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		const errorWorkflowId = errorWorkflow === NONE ? '' : errorWorkflow;
		try {
			await api.patch(wsPath(`/workflows/${wf.id}`), { description, errorWorkflowId });
			wf.description = description;
			wf.errorWorkflowId = errorWorkflowId;
			toast.success(t('wf.settings.saved'));
			open = false;
		} catch (err) {
			toast.error(err instanceof ApiError ? err.message : t('error.generic'));
		} finally {
			busy = false;
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-lg">
		<form onsubmit={save} class="grid gap-5">
			<Dialog.Header>
				<Dialog.Title>{t('wf.settings')}</Dialog.Title>
				<Dialog.Description>{wf.name}</Dialog.Description>
			</Dialog.Header>
			<Field.Group>
				<Field.Field>
					<Field.Label for="wf-description">{t('Description')}</Field.Label>
					<Textarea id="wf-description" bind:value={description} rows={3} disabled={readonly} />
				</Field.Field>
				<Field.Field>
					<Field.Label for="wf-error">{t('wf.errorWorkflow')}</Field.Label>
					<OptionSelect id="wf-error" bind:value={errorWorkflow} {options} disabled={readonly} />
					<Field.Description>{t('wf.errorWorkflow.help')}</Field.Description>
				</Field.Field>
			</Field.Group>
			<Dialog.Footer>
				<Button variant="outline" type="button" onclick={() => (open = false)}>{t('Cancel')}</Button>
				{#if !readonly}<Button type="submit" disabled={busy}>{t('Save')}</Button>{/if}
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
