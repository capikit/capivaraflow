<script lang="ts">
	import { goto } from '$app/navigation';
	import { toast } from 'svelte-sonner';
	import { AppWindow, Box, Copy as CopyIcon, CornerUpRight, Globe, LayoutDashboard, Lock, Plug, ShieldCheck, Undo2, Wrench } from '@lucide/svelte';
	import type { Component } from 'svelte';
	import { copyText } from '#lib/copy.js';
	import { api } from '#lib/api.js';
	import { can, wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import Tip from '#lib/components/Tip.svelte';
	import StateDot from './StateDot.svelte';
	import { fail } from './actions.js';
	import { kindPath, resourceHref } from './kinds.js';
	import { remedy, stretches, type Said, type Stop, type Why } from './why.js';

	// The path a visitor takes to a container, from the domain to its
	// copies, and where it breaks: the reason, the cause when the server
	// sees it, and a button for what solves it. The same answer capi
	// container show prints.
	let { why, onedit, done }: { why: Why; onedit: () => void; done: () => unknown } = $props();

	const icons: Record<Stop['what'], Component> = {
		domain: Globe,
		https: Lock,
		firewall: ShieldCheck,
		port: Plug,
		copies: Box,
		app: AppWindow,
		panel: LayoutDashboard,
		redirect: CornerUpRight
	};
	const tones = { ok: 'ok', failed: 'bad', starting: 'busy', off: 'off' } as const;

	/** A sentence of the server in the reader's language; one this page does
	 * not know (a newer server) is shown as it came. */
	function say(s: Said): string {
		const key = `why.${s.code}`;
		const said = t(key, s.args);
		return said === key ? s.text : said;
	}

	const parts = $derived(stretches(why.path));
	const wrong = $derived(why.cause ?? why.reason);
	const trouble = $derived(why.works ? !!why.reason : !!(wrong || why.solve || why.lines?.length));
	const what = $derived(remedy(why));
	let busy = $state(false);

	async function solve() {
		const s = why.solve;
		if (!s?.kind || !s.name) return;
		if (what === 'edit') return onedit();
		if (what === 'go') return void goto(resourceHref(s.kind, s.name));
		busy = true;
		try {
			if (what === 'act') await api.post(wsPath(`${kindPath(s.kind, s.name)}/actions/${s.action}`), { args: {} });
			else await api.patch(wsPath(kindPath(s.kind, s.name)), { kind: s.kind, name: s.name, ...s.set });
			toast.success(t('Saved'));
			await done();
		} catch (e) {
			fail(e);
		}
		busy = false;
	}

	const copy = () => copyText(why.solve?.command ?? '');
</script>

{#snippet wrote(lines: string[] | undefined)}
	{#if lines?.length}
		<div class="w-full min-w-0">
			<div class="mb-1 text-xs text-muted-foreground">{t('infra.lines')}</div>
			<pre class="max-h-60 overflow-auto rounded-md border bg-muted/40 p-3 font-mono text-xs [overflow-wrap:anywhere] whitespace-pre-wrap text-foreground">{lines.join('\n')}</pre>
		</div>
	{/if}
{/snippet}

<section class="mt-6" aria-labelledby="path-title" data-testid="why">
	<h2 id="path-title" class="mb-2 text-sm font-medium">{t('infra.path.title')}</h2>
	<div class="divide-y rounded-xl border bg-card text-sm">
		{#each parts as part, i (i)}
			<ul class="flex flex-col gap-2 px-4 py-3">
				{#each part as s, j (j)}
					{@const Icon = icons[s.what] ?? Globe}
					<li class="grid grid-cols-[1rem_minmax(0,1fr)_auto] items-start gap-x-3 sm:grid-cols-[1rem_6rem_minmax(0,1fr)_auto]" data-stop={s.what} data-state={s.state}>
						<Icon class="mt-0.5 size-4 text-muted-foreground" />
						<span class="text-muted-foreground max-sm:hidden">{t(`infra.stop.${s.what}`)}</span>
						<span class="min-w-0 [overflow-wrap:anywhere]" class:font-medium={j === 0}>
							<span class="block text-xs font-normal text-muted-foreground sm:hidden">{t(`infra.stop.${s.what}`)}</span>
							{say(s)}
						</span>
						{#if s.state !== 'note'}
							<span class="flex h-5 items-center"><StateDot tone={tones[s.state]} label={t(`infra.stop.state.${s.state}`)} /></span>
						{/if}
					</li>
				{/each}
			</ul>
		{/each}
	</div>

	{#if trouble}
		<Alert.Root class="mt-3" variant={why.path.some((s) => s.state === 'failed') ? 'destructive' : 'default'} data-testid="trouble">
			<Wrench />
			<Alert.Title class="line-clamp-none [overflow-wrap:anywhere] first-letter:uppercase">
				{why.works ? t('infra.trouble.new') : wrong ? say(wrong) : t('infra.trouble')}
			</Alert.Title>
			<Alert.Description class="flex w-full min-w-0 flex-col items-start gap-3 text-foreground">
				{#if why.works && wrong}
					<div class="[overflow-wrap:anywhere] first-letter:uppercase">{say(wrong)}</div>
				{/if}
				{#if why.cause && why.reason}
					<div class="[overflow-wrap:anywhere] text-muted-foreground first-letter:uppercase">{say(why.reason)}</div>
				{/if}
				{@render wrote(why.lines)}
				{#if why.solve}
					<div class="flex w-full min-w-0 flex-wrap items-center gap-x-3 gap-y-2">
						{#if what && (what === 'go' || can('edit'))}
							<Button size="sm" disabled={busy} onclick={solve}><span class="first-letter:uppercase">{say(why.solve) || t('infra.menu.open')}</span></Button>
						{:else if why.solve.code}
							<p class="first-letter:uppercase">{say(why.solve)}</p>
						{/if}
						{#if why.solve.command}
							<span class="inline-flex min-w-0 items-center gap-1 text-xs text-muted-foreground">
								<code class="min-w-0 font-mono [overflow-wrap:anywhere]">{why.solve.command}</code>
								<Tip text={t('Copy')}>
									{#snippet trigger(tip)}<Button {...tip} variant="ghost" size="icon-sm" aria-label={t('infra.command.copy')} onclick={copy}><CopyIcon /></Button>{/snippet}
								</Tip>
							</span>
						{/if}
					</div>
				{/if}
			</Alert.Description>
		</Alert.Root>
	{/if}

	{#if why.refused}
		{@const r = why.refused}
		<Alert.Root class="mt-3" data-testid="refused">
			<Undo2 />
			<Alert.Title class="line-clamp-none [overflow-wrap:anywhere]">{t('infra.refused.title', { n: r.version })}</Alert.Title>
			<Alert.Description class="flex w-full min-w-0 flex-col items-start gap-3 text-foreground">
				<div class="[overflow-wrap:anywhere] first-letter:uppercase">{say(r.reason)}</div>
				{@render wrote(r.lines)}
				{#if r.back}<div class="text-muted-foreground">{t(why.works ? 'infra.refused.works' : 'infra.refused.back', { n: r.back, now: r.now ?? r.back })}</div>{/if}
			</Alert.Description>
		</Alert.Root>
	{/if}
</section>
