<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import { confirmAction, chooseAction, askText } from '#lib/ask/ask.svelte.js';
	import {
		MoreHorizontal,
		Trash2,
		Copy,
		FolderInput,
		ExternalLink,
		Pencil,
		Power,
		SquareArrowOutUpRight
	} from '@lucide/svelte';
	import { goto } from '$app/navigation';
	import * as ContextMenu from '#lib/components/ui/context-menu/index.js';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath, can, nodeType } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import StepIcon from '#lib/components/StepIcon.svelte';
	import { catColor } from '#lib/node-meta.js';
	import type { WorkflowSummary, Workflow } from '#lib/types.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import StatusDot from '#lib/editor/StatusDot.svelte';

	// One workflow as a row of a list: its steps left to right as they run, its
	// state and quick actions. Rows stack on phones.
	let {
		w,
		project,
		onchanged,
		onmove
	}: {
		w: WorkflowSummary;
		project?: string;
		onchanged: () => void;
		onmove?: (w: WorkflowSummary) => void;
	} = $props();

	async function toggle(w: WorkflowSummary, active: boolean) {
		if (active && !w.publishedVersionId) {
			toast.info(t('publish.needed'));
			return;
		}
		try {
			await api.post(wsPath(`/workflows/${w.id}/activate`), { active });
			w.active = active;
			toast.success(active ? t('activated.toast') : t('deactivated.toast'));
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		}
	}

	async function remove(w: WorkflowSummary) {
		// A workflow that owns infrastructure asks what happens to it.
		let held: { kind: string; name: string }[] = [];
		try {
			held = await api.get(wsPath(`/workflows/${w.id}/infra`));
		} catch {
			held = [];
		}
		let query = '';
		if (held.length) {
			const choice = await chooseAction({
				title: t('confirm.delete', { name: w.name }),
				body:
					t('workflow.delete.resources') +
					': ' +
					held.map((r) => `${t('kind.' + r.kind)} ${r.name}`).join(', ') +
					'. ' +
					t('workflow.delete.resourcesHelp'),
				action: t('workflow.delete.keep'),
				alt: t('workflow.delete.deleteThem')
			});
			if (!choice) return;
			query = choice === 'alt' ? '?resources=delete' : '?resources=keep';
		} else if (
			!(await confirmAction({
				title: t('confirm.delete', { name: w.name }),
				action: t('Delete'),
				destructive: true
			}))
		)
			return;
		try {
			await api.del(wsPath(`/workflows/${w.id}${query}`));
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
			return;
		}
		toast.success(t('Deleted'));
		onchanged();
	}

	async function rename(w: WorkflowSummary) {
		const name = await askText({
			title: t('Rename workflow'),
			label: t('Name'),
			value: w.name,
			action: t('Rename')
		});
		if (!name || name === w.name) return;
		try {
			await api.patch(wsPath(`/workflows/${w.id}`), { name });
			onchanged();
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		}
	}

	async function duplicate(w: WorkflowSummary) {
		const full = await api.get<Workflow>(wsPath(`/workflows/${w.id}`));
		await api.post(wsPath('/workflows'), {
			name: full.name + ' (copy)',
			description: full.description,
			graph: full.graph,
			projectId: full.projectId,
			folderId: full.folderId
		});
		onchanged();
	}
</script>

<ContextMenu.Root>
	<ContextMenu.Trigger>
		{#snippet child({ props })}
			<div
				{...props}
				class="group/row relative grid grid-cols-[1fr_auto] items-center gap-x-6 gap-y-2 px-4 py-4 transition-colors hover:bg-accent/50 sm:px-8 md:grid-cols-[minmax(0,1.3fr)_minmax(0,1fr)_11rem_5.5rem]"
			>
				<a href="/workflow/{w.id}" class="absolute inset-0" aria-label="{t('Open')} {w.name}"></a>
				<div class="min-w-0">
					<div class="truncate text-[15px] font-medium">{w.name}</div>
					<div class="mt-0.5 flex flex-wrap items-center gap-x-2 text-[13px] text-muted-foreground">
						{#if project}<span class="truncate">{project}</span><span aria-hidden="true">
								/
							</span>{/if}
						{#if w.publishedVersionId}
							<span class="flex items-center gap-1.5">
								<span
									class="size-2 rounded-full {w.active
										? 'bg-primary'
										: 'bg-muted-foreground/50'}"
								></span>{w.active ? t('Active') : t('Published, not active')}
							</span>
						{:else}
							<span>{t('Draft')}</span>
						{/if}
						{#if w.failing}
							<span class="text-destructive">{t(w.failing.check ? 'failing.checks' : 'failing.times', { n: w.failing.runs })}</span>
						{/if}
						<span>{t('Updated {time}', { time: relTime(w.updatedAt) })}</span>
					</div>
				</div>
				<!-- the steps, left to right as they run -->
				<div
					class="col-span-2 row-start-2 flex h-8 min-w-0 flex-wrap items-center gap-1 overflow-hidden md:col-span-1 md:row-start-auto"
					aria-label={t(w.nodeCount === 1 ? '1 step' : '{n} steps', { n: w.nodeCount })}
				>
					{#each (w.nodeTypes ?? []).slice(0, 5) as nt, i}
						{@const d = nodeType(nt)}
						{#if i > 0}<span class="h-px w-2.5 shrink-0 bg-border"></span>{/if}
						<Tip text={d?.displayName ?? nt}>
							{#snippet trigger(tip)}<span
									class="grid size-8 shrink-0 place-items-center rounded-md bg-accent"
									style:color={catColor(d?.category)}
									{...tip}
								>
									<StepIcon type={d} class="size-3.5" strokeWidth={2.1} />
								</span>{/snippet}
						</Tip>
					{/each}
					{#if (w.nodeTypes?.length ?? 0) > 5}
						<span class="ml-1 shrink-0 text-xs text-muted-foreground tabular-nums">
							+{(w.nodeTypes?.length ?? 0) - 5}
						</span>
					{/if}
				</div>
				<span
					class="hidden items-center gap-1.5 text-[13px] whitespace-nowrap text-muted-foreground md:flex"
				>
					<!-- the column is already called "Last run": only the time -->
					{#if w.lastStatus}<StatusDot status={w.lastStatus} />{relTime(w.lastRunAt)}{:else}{t('Never run')}{/if}
				</span>
				<div
					class="relative z-10 col-start-2 row-start-1 flex items-center gap-1 md:col-start-auto md:row-start-auto"
				>
					<Switch
						checked={w.active}
						disabled={!can('edit')}
						onCheckedChange={(v) => toggle(w, v)}
						aria-label={t('Active')}
					/>
					{#if can('edit')}
						<DropdownMenu.Root>
							<DropdownMenu.Trigger
								class="grid size-8 place-items-center rounded-md text-muted-foreground hover:bg-accent"
								aria-label={t('More')}
							>
								<MoreHorizontal class="size-4" />
							</DropdownMenu.Trigger>
							<DropdownMenu.Content align="end">
								<DropdownMenu.Group>
									<DropdownMenu.Item onclick={() => duplicate(w)}>
										<Copy />{t('Duplicate')}
									</DropdownMenu.Item>
									{#if onmove}<DropdownMenu.Item onclick={() => onmove(w)}>
											<FolderInput />{t('Move to…')}
										</DropdownMenu.Item>{/if}
									<DropdownMenu.Item variant="destructive" onclick={() => remove(w)}>
										<Trash2 />{t('Delete')}
									</DropdownMenu.Item>
								</DropdownMenu.Group>
							</DropdownMenu.Content>
						</DropdownMenu.Root>
					{/if}
				</div>
			</div>
		{/snippet}
	</ContextMenu.Trigger>
	<ContextMenu.Content class="w-56">
		<ContextMenu.Label class="truncate">{w.name}</ContextMenu.Label>
		<ContextMenu.Item onSelect={() => goto(`/workflow/${w.id}`)}>
			<ExternalLink />{t('Open')}
		</ContextMenu.Item>
		<ContextMenu.Item onSelect={() => window.open(`/workflow/${w.id}`, '_blank', 'noopener')}>
			<SquareArrowOutUpRight />{t('Open in a new tab')}
		</ContextMenu.Item>
		{#if can('edit')}
			<ContextMenu.Separator />
			<ContextMenu.Item onSelect={() => toggle(w, !w.active)}>
				<Power />{w.active ? t('Deactivate') : t('Activate')}
			</ContextMenu.Item>
			<ContextMenu.Item onSelect={() => rename(w)}><Pencil />{t('Rename')}</ContextMenu.Item>
			<ContextMenu.Item onSelect={() => duplicate(w)}><Copy />{t('Duplicate')}</ContextMenu.Item>
			{#if onmove}<ContextMenu.Item onSelect={() => onmove(w)}>
					<FolderInput />{t('Move to…')}
				</ContextMenu.Item>{/if}
			<ContextMenu.Separator />
			<ContextMenu.Item variant="destructive" onSelect={() => remove(w)}>
				<Trash2 />{t('Delete')}
			</ContextMenu.Item>
		{/if}
	</ContextMenu.Content>
</ContextMenu.Root>
