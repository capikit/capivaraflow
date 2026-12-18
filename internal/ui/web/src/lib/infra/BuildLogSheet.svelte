<script lang="ts">
	import { api } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ImageBuild } from '#lib/types.js';
	import * as Sheet from '#lib/components/ui/sheet/index.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import StateDot from './StateDot.svelte';
	import { buildState } from './images.js';
	import { fail } from './actions.js';

	// The output of an image's last build, followed while it builds.
	let { open = $bindable(false), name }: { open?: boolean; name: string } = $props();
	let build = $state<ImageBuild | null>(null);
	let pre = $state<HTMLElement | null>(null);

	async function load() {
		try {
			build = await api.get<ImageBuild>(wsPath(`/image-builds/${name}`));
		} catch (e) {
			fail(e);
		}
	}
	$effect(() => {
		if (!open || !name) return;
		build = null;
		load();
		const timer = setInterval(() => {
			if (build?.status === 'building') load();
		}, 2000);
		return () => clearInterval(timer);
	});
	// Keep the newest lines in view while the build runs.
	$effect(() => {
		if (build?.log && pre && build.status === 'building') pre.scrollTop = pre.scrollHeight;
	});
</script>

<Sheet.Root bind:open>
	<Sheet.Content side="right" class="flex data-[side=right]:w-full flex-col gap-0 sm:max-w-2xl">
		<Sheet.Header class="border-b">
			<Sheet.Title class="flex flex-wrap items-center gap-x-3 gap-y-1">
				<span class="font-mono">local/{name}</span>
				{#if build}
					{@const st = buildState(build)}
					<StateDot tone={st.tone} label={t(st.label)} />
				{/if}
			</Sheet.Title>
			<Sheet.Description>{t('image.log.body')}</Sheet.Description>
		</Sheet.Header>
		{#if build?.error}
			<div class="border-b p-3">
				<Alert.Root variant="destructive">
					<Alert.Description class="break-words whitespace-pre-wrap">{build.error}</Alert.Description>
				</Alert.Root>
			</div>
		{/if}
		<div bind:this={pre} class="min-h-0 flex-1 overflow-auto bg-muted/30 p-3">
			{#if build === null}
				<Skeleton class="h-24" />
			{:else if !build.log}
				<p class="text-sm text-muted-foreground">{t('image.log.empty')}</p>
			{:else}
				<pre class="font-mono text-xs leading-relaxed break-words whitespace-pre-wrap">{build.log}</pre>
			{/if}
		</div>
	</Sheet.Content>
</Sheet.Root>
