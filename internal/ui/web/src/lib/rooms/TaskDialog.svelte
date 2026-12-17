<script lang="ts">
	// "Assign task": who does it (one agent), what exactly (the scope, from
	// the message, editable) and, optionally, the workflow it works on. The
	// room's creator or an administrator confirms it, and only then it runs;
	// others propose it for them to approve.
	import { untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { ShieldCheck } from '@lucide/svelte';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { RoomMessage, RoomTask, WorkflowSummary } from '#lib/types.js';
	import type { RoomState } from './room.svelte.js';

	let {
		open = $bindable(false),
		rs,
		from,
		scope: initial = ''
	}: { open?: boolean; rs: RoomState; from: RoomMessage | null; scope?: string } = $props();

	let assignee = $state('');
	let scope = $state('');
	let workflow = $state('none');
	let workflows = $state<WorkflowSummary[]>([]);
	let saving = $state(false);
	let error = $state('');
	// A workflow room's tasks work on its workflow.
	const fixed = $derived(rs.room?.workflowId ?? '');

	// Fill the form when it opens; later changes of the room must not wipe
	// what is being written.
	$effect(() => {
		if (open) untrack(reset);
	});
	function reset() {
		error = '';
		scope = initial || (from?.text ?? '');
		// The agent the text opens with ("@Ana add a retry"), the author of
		// the message, or the first agent.
		const lead = /^\s*@([\p{L}\p{N}][\p{L}\p{N}_.-]*)/u.exec(scope)?.[1]?.toLowerCase();
		const named = rs.participants.find((p) => p.name.toLowerCase() === lead);
		assignee =
			named?.id ??
			(from?.authorKind === 'agent' && rs.participants.some((p) => p.id === from.authorId)
				? from.authorId
				: (rs.participants[0]?.id ?? ''));
		workflow = fixed || 'none';
		if (!fixed)
			api
				.get<WorkflowSummary[]>(wsPath('/workflows'))
				.then((w) => (workflows = w))
				.catch(() => {});
	}
	const agentOptions = $derived(
		rs.participants.map((p) => ({
			value: p.id,
			label: '@' + p.name + (p.model ? ` (${p.model})` : '')
		}))
	);
	const workflowOptions = $derived([
		{ value: 'none', label: t('No workflow') },
		...workflows.map((w) => ({ value: w.id, label: w.name }))
	]);

	async function submit(e: Event) {
		e.preventDefault();
		saving = true;
		error = '';
		try {
			const task = await api.post<RoomTask>(rs.path('/tasks'), {
				assigneeId: assignee,
				scope,
				workflowId: workflow === 'none' ? '' : workflow,
				messageId: from?.id ?? ''
			});
			if (rs.canManage) {
				const done = await api.post<RoomTask>(rs.path(`/tasks/${task.id}/approve`));
				toast.success(
					done.state === 'queued'
						? t('room.task.queued')
						: workflow === 'none'
							? t('room.task.assigned')
							: t('room.task.running')
				);
			} else toast.success(t('room.task.proposed'));
			open = false;
		} catch (err) {
			error = err instanceof ApiError ? err.message : t('error.generic');
		} finally {
			saving = false;
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-lg">
		<form onsubmit={submit} class="flex flex-col gap-4">
			<Dialog.Header>
				<Dialog.Title>{t('Assign task')}</Dialog.Title>
				<Dialog.Description>{t('room.task.d')}</Dialog.Description>
			</Dialog.Header>
			<Field.Group>
				<Field.Field>
					<Field.Label for="task-assignee">{t('Assignee')}</Field.Label>
					<OptionSelect
						id="task-assignee"
						bind:value={assignee}
						options={agentOptions}
						placeholder={t('Choose an agent')}
					/>
				</Field.Field>
				<Field.Field data-invalid={error ? true : undefined}>
					<Field.Label for="task-scope">{t('Scope')}</Field.Label>
					<Textarea
						id="task-scope"
						bind:value={scope}
						rows={5}
						maxlength={8000}
						aria-invalid={error ? true : undefined}
					/>
					<Field.Description>{t('room.task.scope.d')}</Field.Description>
					{#if error}<Field.Error>{error}</Field.Error>{/if}
				</Field.Field>
				{#if fixed}
					<p class="text-[12.5px] text-pretty text-muted-foreground">
						{t('room.task.thisworkflow.d')}
					</p>
				{:else}
					<Field.Field>
						<Field.Label for="task-workflow">{t('Workflow')}</Field.Label>
						<OptionSelect id="task-workflow" bind:value={workflow} options={workflowOptions} />
						<Field.Description>
							{workflow === 'none' ? t('room.task.noworkflow.d') : t('room.task.workflow.d')}
						</Field.Description>
					</Field.Field>
				{/if}
			</Field.Group>
			{#if !rs.canManage}
				<Alert.Root>
					<ShieldCheck />
					<Alert.Description>{t('room.task.approval')}</Alert.Description>
				</Alert.Root>
			{/if}
			<Dialog.Footer>
				<Button type="button" variant="ghost" onclick={() => (open = false)}>{t('Cancel')}</Button>
				<Button type="submit" disabled={!assignee || !scope.trim() || saving}>
					{#if saving}<Spinner data-icon="inline-start" />{/if}{rs.canManage
						? t('Confirm task')
						: t('Propose task')}
				</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
