<script lang="ts">
	import { ArrowLeft, RotateCcw } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { i18n, relTime, t } from '#lib/i18n/index.svelte.js';
	import { showDate } from '#lib/data/days.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { cn } from '#lib/utils.js';
	import type { App, AppVersion } from '#lib/types.js';
	import AppVersionView from './AppVersionView.svelte';

	// What the app was after each change: the list at the left, the version
	// chosen at the right (on a phone, one and then the other), and the way
	// back to it.
	let {
		open = $bindable(false),
		appId,
		before,
		onback
	}: {
		open?: boolean;
		appId: string;
		/** Waits for the changes of the screen that are on their way. */
		before: () => Promise<void>;
		/** The app went back to a version. */
		onback: (app: App) => void;
	} = $props();

	const KEPT = 30; // domain.AppVersionsKept
	const at = (path = '') => wsPath(`/apps/${encodeURIComponent(appId)}/versions${path}`);
	const say = (e: unknown) => toast.error(e instanceof ApiError ? e.message : t('error.generic'));

	let list = $state<AppVersion[] | null>(null);
	let chosen = $state(0);
	let seen = $state<AppVersion | null>(null);
	let going = $state(false);

	$effect(() => {
		if (!open) return;
		list = seen = null;
		chosen = 0;
		before()
			.then(() => api.get<AppVersion[]>(at()))
			.then((l) => (list = l))
			.catch(say);
	});

	async function look(n: number) {
		chosen = n;
		seen = null;
		try {
			const v = await api.get<AppVersion>(at('/' + n));
			if (chosen === n) seen = v;
		} catch (e) {
			chosen = 0;
			say(e);
		}
	}

	async function goBack(v: AppVersion) {
		going = true;
		try {
			const app = await api.post<App>(at(`/${v.number}/restore`), {});
			open = false;
			onback(app);
			toast.success(t('app.version.back', { n: v.number }));
		} catch (e) {
			say(e);
		} finally {
			going = false;
		}
	}

	const few = (titles: string[]) =>
		(titles.length > 3 ? [...titles.slice(0, 2), t('app.version.more', { n: titles.length - 2 })] : titles).join(', ');
	/** What a version changed, a line each. */
	function what(v: AppVersion): string[] {
		if (!v.source) return [t('app.version.first')];
		const { added, changed, removed, order, look, details } = v.changes;
		return [
			v.restoredFrom ? t('infra.version.restoredFrom', { n: v.restoredFrom }) : '',
			added?.length ? t('app.version.added', { pages: few(added) }) : '',
			changed?.length ? t('app.version.changed', { pages: few(changed) }) : '',
			removed?.length ? t('app.version.removed', { pages: few(removed) }) : '',
			// Everything is new in the first.
			...(v.number > 1 ? [order && t('app.version.order'), look && t('app.version.look'), details && t('app.version.details')] : [])
		].filter((s): s is string => !!s);
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content
		class="flex h-[85dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-5xl max-sm:h-dvh max-sm:max-h-dvh max-sm:max-w-none max-sm:rounded-none"
	>
		<Dialog.Header class="shrink-0 border-b p-4 pr-12">
			<Dialog.Title>{t('Versions')}</Dialog.Title>
			<Dialog.Description>{t('app.versions.help', { n: KEPT })}</Dialog.Description>
		</Dialog.Header>
		<div class="flex min-h-0 flex-1">
			<div class={cn('w-full overflow-y-auto p-2 md:w-80 md:shrink-0 md:border-r', chosen && 'max-md:hidden')}>
				{#if !list}
					<div class="flex flex-col gap-2 p-2"><Skeleton class="h-16" /><Skeleton class="h-16" /></div>
				{:else}
					{#if list.length === 1}<p class="p-2 text-pretty text-muted-foreground">{t('app.versions.none')}</p>{/if}
					<ul class="flex flex-col gap-1">
						{#each list as v (v.number)}
							<li>
								<button
									class={cn('flex w-full flex-col gap-0.5 rounded-lg px-3 py-2.5 text-left', chosen === v.number ? 'bg-ring/15' : 'hover:bg-accent/60')}
									aria-pressed={chosen === v.number}
									onclick={() => look(v.number)}
								>
									<span class="flex items-center gap-2">
										<span class="font-medium">{t('infra.version', { n: v.number })}</span>
										{#if v.current}<Badge>{t('infra.version.current')}</Badge>{/if}
										<span class="ml-auto shrink-0 text-xs text-muted-foreground">{relTime(v.updatedAt)}</span>
									</span>
									{#if v.source}
										<span class="truncate text-xs text-muted-foreground">
											{[v.actorName, t('app.version.by.' + v.source)].filter(Boolean).join(', ')}
										</span>
									{/if}
									{#each what(v) as line (line)}<span class="text-xs text-pretty">{line}</span>{/each}
								</button>
							</li>
						{/each}
					</ul>
				{/if}
			</div>
			<div class={cn('flex min-w-0 flex-1 flex-col', !chosen && 'max-md:hidden')}>
				{#if !chosen}
					<p class="m-auto p-6 text-center text-muted-foreground">{t('app.versions.choose')}</p>
				{:else}
					<div class="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-2 border-b px-4 py-2">
						<Button variant="ghost" size="icon" class="-ml-2 size-10 md:hidden" aria-label={t('Back')} onclick={() => (chosen = 0)}><ArrowLeft /></Button>
						<div class="min-w-0 flex-1">
							<h2 class="font-medium">{t('infra.version', { n: chosen })}</h2>
							{#if seen}<p class="text-xs text-muted-foreground">{showDate(seen.updatedAt, i18n.locale)}</p>{/if}
						</div>
						{#if seen && !seen.current}
							<Button size="sm" class="pointer-coarse:h-10" disabled={going} onclick={() => seen && goBack(seen)}>
								<RotateCcw data-icon="inline-start" />{t('infra.version.restore')}
							</Button>
						{/if}
					</div>
					{#if seen?.app}
						{#key seen.number}<AppVersionView app={seen.app} />{/key}
					{:else}
						<div class="p-4"><Skeleton class="h-48" /></div>
					{/if}
				{/if}
			</div>
		</div>
	</Dialog.Content>
</Dialog.Root>
