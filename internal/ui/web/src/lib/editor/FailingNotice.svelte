<script lang="ts">
	import { TriangleAlert, X } from '@lucide/svelte';
	import { api } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import type { Failing, Workflow } from '#lib/types.js';
	import { editorUI } from './context';

	// Says in the editor that the published version keeps failing, why, and
	// when its schedule tries again.
	const { ed } = editorUI();
	let failing = $state<Failing | undefined>();
	let closed = $state(false);

	// Asked again when a run ends or the workflow is published or switched.
	$effect(() => {
		void ed.wf?.publishedVersionId;
		void ed.wf?.active;
		if (ed.running) return;
		let gone = false;
		api
			.get<Workflow>(wsPath(`/workflows/${ed.id}`))
			.then((w) => {
				if (!gone) failing = w.failing;
			})
			.catch(() => {});
		return () => (gone = true);
	});
</script>

{#if failing && !closed}
	<div class="flex shrink-0 items-start gap-2.5 border-b bg-card py-2 pr-2 pl-3 text-[13px]" role="status">
		<TriangleAlert class="mt-1 size-4 shrink-0 text-destructive" aria-hidden="true" />
		<div class="min-w-0 flex-1 py-0.5">
			<p>
				<span class="font-medium text-destructive">{t(failing.check ? 'failing.checks' : 'failing.times', { n: failing.runs })}</span>{#if failing.nextTry},
					{t('failing.next', { time: relTime(failing.nextTry) })}{/if}.
				{#if failing.error}<span class="line-clamp-2 break-words sm:inline">{failing.error}</span>{/if}
			</p>
			{#if failing.nextTry}<p class="text-muted-foreground max-sm:hidden">{t('failing.help')}</p>{/if}
		</div>
		{#if failing.executionId}
			<Button variant="outline" size="sm" onclick={() => failing?.executionId && ed.showExecution(failing.executionId)}>{t('failing.see')}</Button>
		{/if}
		<Button variant="ghost" size="icon-sm" onclick={() => (closed = true)} aria-label={t('Close')}><X /></Button>
	</div>
{/if}
