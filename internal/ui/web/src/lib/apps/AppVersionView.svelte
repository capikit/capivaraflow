<script lang="ts">
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { App } from '#lib/types.js';
	import AppPageView from './AppPageView.svelte';
	import { provideSite } from './links.js';
	import { preview } from './preview.js';
	import { groupsOf } from './reading.js';
	import { provideSource } from './source.js';
	import { themeClass, themeStyle } from './style.js';

	// A version of an app, drawn as its pages were, with what the tables hold
	// now. To look at only: nothing on it can be pressed.
	let { app }: { app: App } = $props();

	let pageId = $state('');
	const current = $derived(app.pages.find((p) => p.id === pageId) ?? app.pages[0]);
	provideSite(() => ({ pages: app.pages, address: () => '#' }));
	provideSource(preview(() => app.id, () => current?.filters ?? []));
</script>

<div class="flex min-h-0 flex-1 flex-col">
	{#if app.pages.length > 1}
		<div class="shrink-0 border-b px-4 py-2">
			<OptionSelect
				size="sm"
				class="w-full pointer-coarse:h-10! sm:w-64"
				value={current?.id}
				onValueChange={(v) => (pageId = v)}
				options={groupsOf(app.pages).flatMap((g) => g.pages.map((p) => ({ value: p.id, label: p.title, group: g.title })))}
				aria-label={t('Page')}
			/>
		</div>
	{/if}
	<!-- svelte-ignore a11y_no_noninteractive_tabindex -- keys scroll it -->
	<div class="min-h-0 flex-1 overflow-y-auto" tabindex="0" role="region" aria-label={current?.title}>
		{#if current}
			{#key current.id}
				<div class="app-root min-h-full {themeClass(app.theme)}" style={themeStyle(app.theme)} inert>
					<AppPageView slug={app.id} page={current} />
				</div>
			{/key}
		{/if}
	</div>
</div>
