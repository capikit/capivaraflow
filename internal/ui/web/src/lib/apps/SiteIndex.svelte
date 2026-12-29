<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.js';
	import { useSite } from './links.js';
	import { indexOf } from './reading.js';

	// The pages of the app by group, each with its summary: the way in to a
	// site of many pages. It follows the pages, so it never goes out of date.
	let { groups }: { groups?: unknown } = $props();
	const site = useSite();
	const shown = $derived(indexOf(site?.()?.pages ?? [], groups));
</script>

{#if shown.length}
	<div class="flex flex-col gap-10">
		{#each shown as g, i (g.title || i)}
			<section aria-label={g.title || t('Pages')} class="flex flex-col gap-4">
				{#if g.title}
					<div class="flex flex-col gap-1">
						<h2 class="font-display text-xl font-semibold tracking-tight">{g.title}</h2>
						{#if g.text}<p class="max-w-prose text-muted-foreground">{g.text}</p>{/if}
					</div>
				{/if}
				<ul class="grid grid-cols-[repeat(auto-fill,minmax(min(100%,17rem),1fr))] gap-x-8 border-t">
					{#each g.pages as p (p.id)}
						<li class="border-b">
							<a href={site!()!.address(p.path)} class="group/page flex h-full flex-col gap-0.5 py-3 outline-offset-2">
								<span class="font-medium underline-offset-4 group-hover/page:text-primary group-hover/page:underline">{p.title}</span>
								{#if p.summary}<span class="text-sm text-pretty text-muted-foreground">{p.summary}</span>{/if}
							</a>
						</li>
					{/each}
				</ul>
			</section>
		{/each}
	</div>
{:else}
	<p class="text-sm text-muted-foreground">{t('site.index.empty')}</p>
{/if}
