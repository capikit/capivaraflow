<script lang="ts">
	import Mascot from '#lib/components/Mascot.svelte';
	import type { Snippet } from 'svelte';
	import Logo from './Logo.svelte';
	import welcome from '#lib/assets/welcome.webp';
	import { t } from '#lib/i18n/index.svelte.js';
	let { title, body, children }: { title: string; body: string; children: Snippet } = $props();
</script>

<!-- Left: the form. Right: the welcome picture. -->
<div class="grid min-h-dvh lg:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
	<main class="flex flex-col justify-between px-6 py-8 sm:px-12">
		<div class="flex items-center gap-2.5 text-[15px] font-semibold tracking-tight">
			<Logo class="size-7" />
			capivaraflow
		</div>
		<div class="mx-auto w-full max-w-sm py-12">
			<!-- Without the picture beside the form (narrow screens), the mascot waves. -->
			<Mascot pose="waving" class="mb-4 w-24 lg:hidden" />
			<h1 class="font-display text-[30px] leading-tight font-semibold tracking-tight text-balance">{title}</h1>
			<p class="mt-2 text-muted-foreground text-pretty">{body}</p>
			<div class="mt-8">{@render children()}</div>
		</div>
		<div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
			<span>{t('Self-hosted and open source')}</span>
			<a href="/legal/terms" class="underline-offset-4 hover:underline">{t('Terms of use')}</a>
			<a href="/legal/privacy" class="underline-offset-4 hover:underline">{t('Privacy and cookies')}</a>
		</div>
	</main>
	<!-- The low-poly capybara on a lily pad under the moon, running a small flow.
	     The picture fills the panel, the same in light and dark mode. -->
	<aside class="relative hidden overflow-hidden border-l bg-[#0b1630] lg:block" aria-hidden="true">
		<img src={welcome} alt="" class="absolute inset-0 size-full object-cover object-[50%_62%]" />
	</aside>
</div>
