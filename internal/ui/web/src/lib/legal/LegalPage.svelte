<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '#lib/api.js';
	import { t, i18n } from '#lib/i18n/index.svelte.js';
	import Logo from '../../routes/Logo.svelte';
	import type { Doc } from './texts.js';
	import type { Locale } from '#lib/i18n/index.svelte.js';

	let { docs, other }: { docs: Record<Locale, Doc>; other: { href: string; label: string } } = $props();
	const doc = $derived(docs[i18n.locale] ?? docs.en);
	let who = $state({ operator: '', contact: '' });

	onMount(async () => {
		try {
			who = (await api.get<{ legal?: typeof who }>('/setup')).legal ?? who;
		} catch {
			// the page still reads without the operator's name
		}
	});

	const fill = (s: string) => {
		const out = s
			.replaceAll('{operator}', who.operator || t('legal.operator.unset'))
			.replaceAll('{contact}', who.contact || t('legal.contact.unset'));
		return out.charAt(0).toUpperCase() + out.slice(1);
	};
</script>

<svelte:head><title>{doc.title} · capivaraflow</title></svelte:head>

<div class="min-h-dvh bg-background">
	<header class="border-b">
		<div class="mx-auto flex max-w-2xl items-center justify-between gap-4 px-6 py-4">
			<a href="/" class="touch-area relative flex items-center gap-2.5 text-[15px] font-semibold tracking-tight">
				<Logo class="size-7" />capivaraflow
			</a>
			<a href={other.href} class="touch-area relative text-sm text-muted-foreground underline-offset-4 hover:underline">{other.label}</a>
		</div>
	</header>
	<main class="mx-auto max-w-2xl px-6 py-12">
		<h1 class="font-display text-[30px] leading-tight font-semibold tracking-tight">{doc.title}</h1>
		<p class="mt-2 text-sm text-muted-foreground">{doc.updated}</p>
		<p class="mt-6 text-[15px] leading-relaxed">{doc.intro}</p>
		{#each doc.sections as s}
			<section class="mt-9">
				<h2 class="text-[17px] font-semibold tracking-tight">{s.h}</h2>
				{#each s.p as p}
					<p class="mt-3 text-[15px] leading-relaxed text-pretty">{fill(p)}</p>
				{/each}
			</section>
		{/each}
	</main>
</div>
