<script lang="ts">
	import { MoreHorizontal, Trash2, Copy, FolderInput } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath, can, nodeType } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { iconFor, catColor } from '#lib/node-meta.js';
	import type { WorkflowSummary, Workflow } from '#lib/types.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import StatusDot from '#lib/editor/StatusDot.svelte';

	// One workflow as a card: its steps, status and quick actions.
	let { w, onchanged, onmove }: { w: WorkflowSummary; onchanged: () => void; onmove?: (w: WorkflowSummary) => void } = $props();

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
		if (!confirm(t('confirm.delete', { name: w.name }))) return;
		await api.del(wsPath(`/workflows/${w.id}`));
		toast.success(t('Deleted'));
		onchanged();
	}

	async function duplicate(w: WorkflowSummary) {
		const full = await api.get<Workflow>(wsPath(`/workflows/${w.id}`));
		await api.post(wsPath('/workflows'), {
			name: full.name + ' (copy)', description: full.description, graph: full.graph,
			projectId: full.projectId, folderId: full.folderId
		});
		onchanged();
	}
</script>

<Card.Root class="group/card relative h-full gap-4 py-4 transition-[border-color,box-shadow] hover:border-foreground/20 hover:shadow-[var(--node-shadow)]">
	<a href="/workflow/{w.id}" class="absolute inset-0 rounded-xl" aria-label="{t('Open')} {w.name}"></a>
	<Card.Header class="px-4">
		<Card.Title class="truncate text-[15px]">{w.name}</Card.Title>
		<Card.Description class="flex items-center gap-2 text-xs">
			{#if w.publishedVersionId}
				<span class="flex items-center gap-1.5"><span class="size-1.5 rounded-full {w.active ? 'bg-success' : 'bg-muted-foreground/50'}"></span>{w.active ? t('Active') : t('Published')}</span>
			{:else}
				<span>{t('Draft')}</span>
			{/if}
			<span>{t('Updated {time}', { time: relTime(w.updatedAt) })}</span>
		</Card.Description>
		{#if can('edit')}
			<Card.Action class="relative z-10">
				<DropdownMenu.Root>
					<DropdownMenu.Trigger class="grid size-7 place-items-center rounded-md text-muted-foreground hover:bg-accent" aria-label={t('More')}>
						<MoreHorizontal class="size-4" />
					</DropdownMenu.Trigger>
					<DropdownMenu.Content align="end">
						<DropdownMenu.Group>
							<DropdownMenu.Item onclick={() => duplicate(w)}><Copy />{t('Duplicate')}</DropdownMenu.Item>
							{#if onmove}<DropdownMenu.Item onclick={() => onmove(w)}><FolderInput />{t('Move to…')}</DropdownMenu.Item>{/if}
							<DropdownMenu.Item variant="destructive" onclick={() => remove(w)}><Trash2 />{t('Delete')}</DropdownMenu.Item>
						</DropdownMenu.Group>
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			</Card.Action>
		{/if}
	</Card.Header>
	<Card.Content class="px-4">
		<!-- the workflow's own steps, top to bottom, in category colours -->
		<div class="flex flex-col items-start" aria-label="{w.nodeCount} {t('nodes')}">
			{#each (w.nodeTypes ?? []).slice(0, 4) as nt, i}
				{@const d = nodeType(nt)}
				{@const Icon = iconFor(d?.icon)}
				{#if i > 0}<span class="ml-[11px] h-2 w-px bg-border"></span>{/if}
				<span class="flex items-center gap-2 text-xs text-muted-foreground">
					<span class="grid size-6 place-items-center rounded-md" style:background="color-mix(in oklch, {catColor(d?.category)} 14%, var(--card))" style:color={catColor(d?.category)}>
						<Icon class="size-3.5" strokeWidth={2.1} />
					</span>
					{d?.displayName ?? nt}
				</span>
			{/each}
			{#if (w.nodeTypes?.length ?? 0) > 4}
				<span class="mt-1 ml-8 text-xs text-muted-foreground">+{(w.nodeTypes?.length ?? 0) - 4}</span>
			{/if}
		</div>
	</Card.Content>
	<Card.Footer class="relative z-10 mt-auto justify-between px-4">
		<span class="flex items-center gap-1.5 text-xs text-muted-foreground">
			{#if w.lastStatus}<StatusDot status={w.lastStatus} />{t('Last run {time}', { time: relTime(w.lastRunAt) })}{:else}{t('Never run')}{/if}
		</span>
		<Switch checked={w.active} disabled={!can('edit')} onCheckedChange={(v) => toggle(w, v)} aria-label={t('Active')} />
	</Card.Footer>
</Card.Root>
