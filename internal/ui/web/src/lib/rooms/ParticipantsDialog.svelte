<script lang="ts">
	// The room's agents and settings. Its creator and workspace administrators
	// change them; everyone else sees who is in the room.
	import ProviderIcon from '#lib/components/ProviderIcon.svelte';
	import { providerKind } from '#lib/provider-kind.js';
	import { untrack } from 'svelte';
	import { Plus, Trash2, ChevronsUpDown } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { Separator } from '#lib/components/ui/separator/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import ModelPicker from '#lib/components/ModelPicker.svelte';
	import { api, ApiError } from '#lib/api.js';
	import { session } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import type { RoomParticipant } from '#lib/types.js';
	import type { RoomState } from './room.svelte.js';

	let { open = $bindable(false), rs }: { open?: boolean; rs: RoomState } = $props();

	type Draft = { id: string; name: string; providerId: string; model: string; instruction: string };
	let drafts = $state<Draft[]>([]);
	let roomName = $state('');
	let plain = $state<'everyone' | 'nobody'>('everyone');
	let saving = $state('');
	let picking = $state<Draft | null>(null);
	let pickerOpen = $state(false);

	// Fill the form when the sheet opens; later changes of the room (an agent
	// saved here) must not wipe what is being typed in another one.
	$effect(() => {
		if (open) untrack(() => reset());
	});
	function reset() {
		drafts = rs.participants.map((p) => ({
			id: p.id,
			name: p.name,
			providerId: p.providerId,
			model: p.model ?? '',
			instruction: p.instruction ?? ''
		}));
		roomName = rs.room?.name ?? '';
		plain = rs.room?.plainCalls ?? 'everyone';
	}
	const readonly = $derived(!rs.canManage);
	const providerName = (id: string) =>
		session.providers.find((p) => p.id === id)?.name ?? t('Choose a model');

	function fail(err: unknown) {
		toast.error(err instanceof ApiError ? err.message : t('error.generic'));
	}
	async function saveRoom() {
		saving = 'room';
		try {
			await api.patch(rs.path(), { name: roomName, plainCalls: plain });
			await rs.refresh();
			toast.success(t('Saved'));
		} catch (err) {
			fail(err);
		} finally {
			saving = '';
		}
	}
	async function save(d: Draft) {
		saving = d.id || 'new';
		try {
			const body = {
				name: d.name,
				providerId: d.providerId,
				model: d.model,
				instruction: d.instruction
			};
			if (d.id) await api.patch(rs.path(`/participants/${d.id}`), body);
			else {
				const p = await api.post<RoomParticipant>(rs.path('/participants'), body);
				d.id = p.id;
			}
			await rs.refresh();
			toast.success(t('Saved'));
		} catch (err) {
			fail(err);
		} finally {
			saving = '';
		}
	}
	async function remove(d: Draft) {
		if (!d.id) {
			drafts = drafts.filter((x) => x !== d);
			return;
		}
		if (
			!(await confirmAction({
				title: t('room.agent.remove', { name: d.name }),
				body: t('room.agent.remove.d'),
				action: t('Remove'),
				destructive: true
			}))
		)
			return;
		try {
			await api.del(rs.path(`/participants/${d.id}`));
			drafts = drafts.filter((x) => x !== d);
			await rs.refresh();
		} catch (err) {
			fail(err);
		}
	}
	function add() {
		const p = session.providers.find((x) => x.installed !== false);
		drafts = [...drafts, { id: '', name: '', providerId: p?.id ?? '', model: '', instruction: '' }];
	}
	function pickModel(d: Draft) {
		picking = d;
		pickerOpen = true;
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="block max-h-[85dvh] gap-0 overflow-y-auto p-0 sm:max-w-lg max-sm:h-dvh max-sm:max-h-dvh max-sm:max-w-none max-sm:rounded-none">
		<Dialog.Header class="p-4 pr-12">
			<Dialog.Title>{t('Agents and settings')}</Dialog.Title>
			<Dialog.Description>
				{readonly ? t('room.agents.readonly') : t('room.agents.d')}
			</Dialog.Description>
		</Dialog.Header>
		<div class="flex flex-col gap-5 px-4 pb-6">
			<Field.Group>
				<Field.Field>
					<Field.Label for="room-name-edit">{t('Name')}</Field.Label>
					<Input id="room-name-edit" bind:value={roomName} maxlength={120} disabled={readonly} />
				</Field.Field>
				<Field.Field>
					<Field.Label>{t('room.plain.label')}</Field.Label>
					<ToggleGroup.Root
						type="single"
						variant="outline"
						value={plain}
						onValueChange={(v) => v && (plain = v as 'everyone' | 'nobody')}
						disabled={readonly}
					>
						<ToggleGroup.Item value="everyone">{t('room.plain.everyone')}</ToggleGroup.Item>
						<ToggleGroup.Item value="nobody">{t('room.plain.nobody')}</ToggleGroup.Item>
					</ToggleGroup.Root>
					<Field.Description>{t('room.plain.d')}</Field.Description>
				</Field.Field>
				{#if !readonly}
					<div class="flex justify-end">
						<Button
							size="sm"
							variant="outline"
							disabled={!roomName.trim() || saving === 'room'}
							onclick={saveRoom}
						>
							{#if saving === 'room'}<Spinner data-icon="inline-start" />{/if}{t('Save')}
						</Button>
					</div>
				{/if}
			</Field.Group>
			<Separator />
			{#each drafts as d, i (i)}
				<div class="flex flex-col gap-3 rounded-lg border p-3">
					<div class="flex items-center gap-2 text-sm font-medium">
						<ProviderIcon kind={providerKind(d.providerId)} />
						<span class="min-w-0 flex-1 truncate">{d.name ? '@' + d.name : t('New agent')}</span>
						{#if !readonly}
							<Button
								variant="ghost"
								size="icon-sm"
								aria-label={t('Remove')}
								onclick={() => remove(d)}
							>
								<Trash2 />
							</Button>
						{/if}
					</div>
					<Field.Group class="gap-3">
						<Field.Field>
							<Field.Label for="agent-name-{i}">{t('Name')}</Field.Label>
							<Input
								id="agent-name-{i}"
								bind:value={d.name}
								maxlength={40}
								disabled={readonly}
								placeholder={t('room.agent.example')}
							/>
							<Field.Description>{t('room.agent.name.d')}</Field.Description>
						</Field.Field>
						<Field.Field>
							<Field.Label>{t('Model')}</Field.Label>
							<Button
								variant="outline"
								class="justify-between"
								disabled={readonly}
								onclick={() => pickModel(d)}
							>
								<span class="min-w-0 truncate">
									{providerName(d.providerId)}{d.model ? ' · ' + d.model : ''}
								</span>
								<ChevronsUpDown data-icon="inline-end" />
							</Button>
						</Field.Field>
						<Field.Field>
							<Field.Label for="agent-instr-{i}">{t('Instruction')}</Field.Label>
							<Textarea
								id="agent-instr-{i}"
								bind:value={d.instruction}
								rows={3}
								maxlength={2000}
								disabled={readonly}
								placeholder={t('room.agent.instruction.placeholder')}
							/>
						</Field.Field>
					</Field.Group>
					{#if !readonly}
						<div class="flex justify-end">
							<Button
								size="sm"
								disabled={!d.name.trim() || !d.providerId || saving === (d.id || 'new')}
								onclick={() => save(d)}
							>
								{#if saving === (d.id || 'new')}<Spinner data-icon="inline-start" />{/if}{d.id
									? t('Save')
									: t('Add')}
							</Button>
						</div>
					{/if}
				</div>
			{:else}
				<p class="text-sm text-muted-foreground">{t('No agents yet')}</p>
			{/each}
			{#if !readonly}
				<Button
					variant="outline"
					onclick={add}
					disabled={drafts.length >= 8 || drafts.some((d) => !d.id)}
				>
					<Plus data-icon="inline-start" />{t('Add agent')}
				</Button>
			{/if}
		</div>
	</Dialog.Content>
</Dialog.Root>

<ModelPicker
	bind:open={pickerOpen}
	providerId={picking?.providerId ?? ''}
	model={picking?.model ?? ''}
	onchoose={(id, m) => {
		if (picking) {
			picking.providerId = id;
			picking.model = m;
		}
	}}
/>
