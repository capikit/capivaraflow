<script lang="ts">
	import type { Snippet } from 'svelte';
	let { title, body, children }: { title: string; body: string; children: Snippet } = $props();
</script>

<!-- Left: the form. Right: a still frame of a workflow being built, drawn in
     the product's own visual language rather than a stock illustration. -->
<div class="grid min-h-dvh lg:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
	<main class="flex flex-col justify-between px-6 py-8 sm:px-12">
		<div class="flex items-center gap-2.5 text-[15px] font-semibold tracking-tight">
			<img src="/favicon.svg" alt="" class="size-7" onerror={(e) => ((e.currentTarget as HTMLImageElement).style.display = 'none')} />
			llmflow
		</div>
		<div class="mx-auto w-full max-w-sm py-12">
			<h1 class="text-[28px] leading-tight font-semibold tracking-tight text-balance">{title}</h1>
			<p class="mt-2 text-muted-foreground text-pretty">{body}</p>
			<div class="mt-8">{@render children()}</div>
		</div>
		<div class="text-xs text-muted-foreground">Self-hosted, open source</div>
	</main>
	<aside class="relative hidden overflow-hidden border-l bg-canvas lg:block" aria-hidden="true">
		<svg class="absolute inset-0 size-full" xmlns="http://www.w3.org/2000/svg">
			<defs>
				<pattern id="dots" width="22" height="22" patternUnits="userSpaceOnUse">
					<circle cx="1" cy="1" r="1" fill="var(--canvas-dot)" />
				</pattern>
			</defs>
			<rect width="100%" height="100%" fill="url(#dots)" />
		</svg>
		<div class="absolute inset-0 flex items-center justify-center">
			<svg viewBox="0 0 560 360" class="w-[min(88%,620px)]">
				<g fill="none" stroke-width="1.6">
					<path d="M150 180 C 205 180, 205 110, 260 110" stroke="var(--muted-foreground)" opacity=".5" />
					<path d="M150 180 C 205 180, 205 250, 260 250" stroke="var(--muted-foreground)" opacity=".5" />
					<path d="M380 110 C 420 110, 420 110, 440 110" stroke="var(--agent)" stroke-dasharray="5 5" />
				</g>
				{#each [{ x: 30, y: 152, c: 'trigger', l: 'Every day 08:00' }, { x: 260, y: 82, c: 'http', l: 'Check status page' }, { x: 260, y: 222, c: 'logic', l: 'Is anything down?' }] as n}
					<g transform="translate({n.x} {n.y})">
						<rect width="120" height="56" rx="10" fill="var(--card)" stroke="var(--border)" />
						<rect x="10" y="14" width="28" height="28" rx="7" fill="var(--cat-{n.c})" opacity=".16" />
						<circle cx="24" cy="28" r="6" fill="var(--cat-{n.c})" />
						<text x="46" y="32" font-size="9.5" fill="var(--foreground)" font-family="inherit">{n.l}</text>
					</g>
				{/each}
				<g transform="translate(440 82)">
					<rect width="110" height="56" rx="10" fill="var(--card)" stroke="var(--agent)" stroke-width="1.5" />
					<rect x="-6" y="-6" width="122" height="68" rx="14" fill="none" stroke="var(--agent)" opacity=".25" />
					<circle cx="24" cy="28" r="6" fill="var(--cat-communication)" />
					<text x="40" y="32" font-size="9.5" fill="var(--foreground)">Send Telegram</text>
				</g>
				<g transform="translate(300 300)">
					<rect width="250" height="40" rx="20" fill="var(--card)" stroke="var(--border)" />
					<circle cx="20" cy="20" r="5" fill="var(--agent)" class="agent-breathe" />
					<text x="34" y="24" font-size="10" fill="var(--muted-foreground)">Adding a Telegram message for alerts…</text>
				</g>
			</svg>
		</div>
	</aside>
</div>
