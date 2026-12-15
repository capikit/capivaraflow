<script lang="ts">
	import type { Snippet } from 'svelte';
	import Logo from './Logo.svelte';
	import mascot from '#lib/assets/mascot.svg';
	import { t } from '#lib/i18n/index.svelte.js';
	let { title, body, children }: { title: string; body: string; children: Snippet } = $props();
</script>

<!-- Left: the form. Right: a still frame of a workflow being built, drawn in
     the product's own visual language rather than a stock illustration. -->
<div class="grid min-h-dvh lg:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
	<main class="flex flex-col justify-between px-6 py-8 sm:px-12">
		<div class="flex items-center gap-2.5 text-[15px] font-semibold tracking-tight">
			<Logo class="size-7" />
			capivaraflow
		</div>
		<div class="mx-auto w-full max-w-sm py-12">
			<img src={mascot} alt="" class="mb-7 h-24 w-auto rounded-lg" />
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
	<!-- A still frame of a workflow being built, drawn in the product's own
	     visual language: steps top to bottom, the AI adding the last one. -->
	<aside class="relative hidden overflow-hidden border-l bg-canvas lg:block" aria-hidden="true">
		<svg class="absolute inset-0 size-full" xmlns="http://www.w3.org/2000/svg">
			<defs>
				<pattern id="grid" width="28" height="28" patternUnits="userSpaceOnUse">
					<path d="M28 0H0V28" fill="none" stroke="var(--canvas-line)" stroke-width="1" />
				</pattern>
			</defs>
			<rect width="100%" height="100%" fill="url(#grid)" />
		</svg>
		<div class="absolute inset-0 flex items-center justify-center">
			<svg viewBox="0 0 420 470" class="h-[min(78%,560px)]" font-family="inherit">
				<g fill="none" stroke-width="1.5">
					<path d="M210 86 V124" stroke="var(--muted-foreground)" opacity=".45" />
					<path d="M210 192 V212 Q210 222 200 222 H120 Q110 222 110 232 V252" stroke="var(--muted-foreground)" opacity=".45" />
					<path d="M210 192 V212 Q210 222 220 222 H300 Q310 222 310 232 V252" stroke="var(--muted-foreground)" opacity=".45" />
					<path d="M310 320 V358" stroke="var(--agent)" stroke-dasharray="5 5" />
				</g>
				{#each [{ x: 110, y: 26, w: 200, c: 'trigger', l: 'Every day at 08:00', s: 'On a schedule' }, { x: 110, y: 124, w: 200, c: 'http', l: 'Check status page', s: 'GET status.example.com' }, { x: 20, y: 252, w: 180, c: 'logic', l: 'All systems up', s: 'Condition: true' }, { x: 220, y: 252, w: 180, c: 'logic', l: 'Something is down', s: 'Condition: false' }] as n}
					<g transform="translate({n.x} {n.y})">
						<rect width={n.w} height="64" rx="12" fill="var(--card)" stroke="var(--border)" />
						<rect width="3" height="64" rx="1.5" fill="var(--cat-{n.c})" />
						<rect x="14" y="16" width="32" height="32" rx="8" fill="var(--cat-{n.c})" opacity=".14" />
						<circle cx="30" cy="32" r="6" fill="var(--cat-{n.c})" />
						<text x="58" y="29" font-size="11.5" font-weight="600" fill="var(--foreground)">{n.l}</text>
						<text x="58" y="45" font-size="9.5" fill="var(--muted-foreground)">{n.s}</text>
					</g>
				{/each}
				<g transform="translate(220 358)">
					<rect x="-6" y="-6" width="192" height="76" rx="17" fill="none" stroke="var(--agent)" opacity=".25" />
					<rect width="180" height="64" rx="12" fill="var(--card)" stroke="var(--agent)" stroke-width="1.5" />
					<rect x="14" y="16" width="32" height="32" rx="8" fill="var(--cat-communication)" opacity=".14" />
					<circle cx="30" cy="32" r="6" fill="var(--cat-communication)" />
					<text x="58" y="29" font-size="11.5" font-weight="600" fill="var(--foreground)">{t('auth.art.step')}</text>
					<text x="58" y="45" font-size="9.5" fill="var(--agent-foreground)">{t('auth.art.by')}</text>
				</g>
			</svg>
		</div>
	</aside>
</div>
