<script lang="ts">
	import { X } from '@lucide/svelte';
	import * as Command from '#lib/components/ui/command/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { buttonVariants } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { AppPage } from '#lib/types.js';
	import { excerpt, groupsOf } from './reading.js';
	import type { Found } from './search.js';

	// The list of pages and the search over what they say, in one window: with
	// nothing typed it is the menu (on a phone, the only one).
	let {
		open = $bindable(false),
		typing = true,
		pages,
		current,
		address
	}: {
		open?: boolean;
		/** Opened to search: the field gets the keyboard. Opened as the menu it
		 *  does not, or a phone's keyboard would cover half of the list. */
		typing?: boolean;
		pages: AppPage[];
		current?: string;
		address: (path: string) => string;
	} = $props();

	let asked = $state('');
	/** The line the arrow keys are on. */
	let at = $state('');
	let find = $state<((asked: string) => Found[]) | null>(null);
	const byId = $derived(new Map(pages.map((p) => [p.id, p])));
	const groups = $derived(groupsOf(pages));
	const found = $derived(asked.trim() && find ? find(asked) : []);

	// The index is made when the window opens for the first time, and again
	// when the pages change.
	$effect(() => {
		if (!open) return;
		const now = pages;
		import('./search.js').then((m) => (find = m.searcher(now)));
	});
	// Before the window is drawn: it opens on the page being read.
	$effect.pre(() => {
		asked = '';
		at = open ? (current ?? '') : '';
	});
	$effect(() => {
		if (found.length) at = found[0].id;
	});
	const close = () => (open = false);
</script>

<Dialog.Root bind:open>
	<Dialog.Content
		showCloseButton={false}
		onOpenAutoFocus={(e) => !typing && e.preventDefault()}
		class="top-0 flex h-dvh max-h-dvh max-w-none translate-y-0 flex-col gap-0 overflow-hidden rounded-none p-0 sm:top-[10dvh] sm:h-auto sm:max-h-[80dvh] sm:max-w-2xl sm:rounded-xl"
	>
		<Dialog.Header class="sr-only">
			<Dialog.Title>{t('site.search')}</Dialog.Title>
			<Dialog.Description>{t('site.search.help')}</Dialog.Description>
		</Dialog.Header>
		<Command.Root shouldFilter={false} bind:value={at} class="min-h-0 rounded-none!">
			<div class="flex items-center gap-1 pb-1 *:first:flex-1">
				<div><Command.Input placeholder={t('site.search')} bind:value={asked} class="h-8 text-base" /></div>
				<Dialog.Close class={buttonVariants({ variant: 'ghost', size: 'icon-lg' })} aria-label={t('Close')}><X /></Dialog.Close>
			</div>
			<Command.List class="max-h-none min-h-0 flex-1 sm:max-h-[66dvh]">
				{#if !asked.trim()}
					{#each groups as g (g.title)}
						<Command.Group
							heading={g.title || undefined}
							class="**:data-[command-group-heading]:px-3 **:data-[command-group-heading]:pt-3 **:data-[command-group-heading]:text-sm **:data-[command-group-heading]:font-semibold **:data-[command-group-heading]:text-foreground"
						>
							{#each g.pages as p (p.id)}
								<Command.LinkItem
									value={p.id}
									href={address(p.path)}
									onSelect={close}
									aria-current={p.id === current ? 'page' : undefined}
									class="min-h-10 px-3 text-muted-foreground data-selected:text-foreground aria-[current=page]:bg-primary/10 aria-[current=page]:font-medium aria-[current=page]:text-foreground"
								>
									{p.title}
								</Command.LinkItem>
							{/each}
						</Command.Group>
					{/each}
				{:else}
					{#each found as f (f.id)}
						{@const p = byId.get(f.page)}
						{#if p}
							<Command.LinkItem
								value={f.id}
								href={address(p.path) + (f.anchor ? '#' + f.anchor : '')}
								onSelect={close}
								class="min-h-10 flex-col items-start gap-0.5 px-3 py-2"
							>
								<span class="font-medium">{p.title}{#if f.heading}<span class="font-normal text-muted-foreground">{' › '}{f.heading}</span>{/if}</span>
								{#if f.text}
									<span class="line-clamp-2 text-muted-foreground">
										{#each excerpt(f.text, f.terms) as piece, i (i)}{#if i % 2}<mark class="bg-transparent font-semibold text-foreground">{piece}</mark>{:else}{piece}{/if}{/each}
									</span>
								{/if}
							</Command.LinkItem>
						{/if}
					{:else}
						{#if find}<p class="px-3 py-8 text-center text-sm text-muted-foreground">{t('site.search.none')}</p>{/if}
					{/each}
				{/if}
			</Command.List>
		</Command.Root>
	</Dialog.Content>
</Dialog.Root>
