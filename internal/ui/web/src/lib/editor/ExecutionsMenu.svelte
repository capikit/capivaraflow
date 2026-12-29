<script lang="ts">
	import { History } from '@lucide/svelte';
	import * as Popover from '#lib/components/ui/popover/index.js';
	import { api } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import type { ExecutionSummary } from '#lib/types.js';
	import { editorUI } from './context';
	import StatusDot from './StatusDot.svelte';

	const { ed } = editorUI();
	let open = $state(false);
	let list = $state<ExecutionSummary[]>([]);

	$effect(() => {
		if (open) api.get<ExecutionSummary[]>(wsPath(`/executions?workflowId=${ed.id}&limit=30`)).then((l) => (list = l));
	});
</script>

<Popover.Root bind:open>
	<Popover.Trigger class="touch-area relative flex h-8 items-center gap-1.5 rounded-md px-2.5 text-[13px] text-muted-foreground hover:bg-accent hover:text-foreground">
		<History class="size-4" /><span class="hidden xl:inline">{t('Executions')}</span>
	</Popover.Trigger>
	<Popover.Content align="end" class="w-80 p-1">
		{#if !list.length}
			<p class="p-4 text-center text-sm text-muted-foreground">{t('empty.executions')}</p>
		{:else}
			<ul class="max-h-96 overflow-y-auto">
				{#each list as ex (ex.id)}
					<li>
						<button
							class="flex w-full items-center gap-2.5 rounded-md px-2.5 py-2 text-left text-[13px] hover:bg-accent {ed.execution?.id === ex.id ? 'bg-accent' : ''}"
							onclick={() => { ed.showExecution(ex.id); open = false; }}
						>
							<StatusDot status={ex.status} />
							<span class="flex-1">{t('status.' + ex.status)}</span>
							<span class="text-xs text-muted-foreground">{ex.check ? t('Check run') : t('mode.' + ex.mode)}</span>
							<span class="w-20 text-right text-xs text-muted-foreground">{relTime(ex.createdAt)}</span>
						</button>
					</li>
				{/each}
			</ul>
		{/if}
	</Popover.Content>
</Popover.Root>
