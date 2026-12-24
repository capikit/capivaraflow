<script lang="ts">
	import { TriangleAlert } from '@lucide/svelte';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import type { WorkflowSummary } from '#lib/types.js';

	// The active workflows that keep failing, on top of the list.
	let { list }: { list: WorkflowSummary[] } = $props();
	const SHOWN = 5;
</script>

{#if list.length}
	<Alert.Root variant="destructive" class="mt-6 max-w-3xl">
		<TriangleAlert />
		<Alert.Title>{t(list.length === 1 ? 'failing.one' : 'failing.many', { n: list.length })}</Alert.Title>
		<Alert.Description>
			<ul class="grid gap-1">
				{#each list.slice(0, SHOWN) as w (w.id)}
					<li class="min-w-0">
						<a
							class="font-medium break-words underline underline-offset-2"
							href="/workflow/{w.id}{w.failing?.executionId ? `?execution=${w.failing.executionId}` : ''}">{w.name}</a
						>:
						{t(w.failing?.check ? 'failing.checks' : 'failing.times', { n: w.failing?.runs ?? 0 })}{#if w.failing?.nextTry}, {t('failing.next', {
								time: relTime(w.failing.nextTry)
							})}{/if}
					</li>
				{/each}
			</ul>
			{#if list.length > SHOWN}<p>{t('failing.more', { n: list.length - SHOWN })}</p>{/if}
			{#if list.some((w) => w.failing?.nextTry)}<p class="mt-1.5 text-muted-foreground">{t('failing.help')}</p>{/if}
		</Alert.Description>
	</Alert.Root>
{/if}
