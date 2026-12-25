<script lang="ts">
	// What a paused step waits for, and its answer without leaving the editor:
	// a decision, a call to its address or a date.
	import { Check, Copy, FastForward, Hourglass, Square, X } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import * as InputGroup from '#lib/components/ui/input-group/index.js';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath, can } from '#lib/session.svelte.js';
	import { t, i18n } from '#lib/i18n/index.svelte.js';
	import type { Wait } from '#lib/types.js';

	let { execution, nodeId }: { execution: string; nodeId: string } = $props();
	let wait = $state<Wait | null>(null);
	let comment = $state('');
	let busy = $state(false);
	let problem = $state('');

	$effect(() => {
		const id = nodeId;
		api
			.get<Wait[]>(wsPath(`/waits?execution=${encodeURIComponent(execution)}`))
			.then((list) => (wait = list.find((w) => w.nodeId === id) ?? null))
			.catch(() => (wait = null));
	});

	const when = (s: string) =>
		new Intl.DateTimeFormat(i18n.locale, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(s));

	function answer(body: { decision?: 'approved' | 'rejected' }) {
		if (body.decision && wait?.info.comment === 'required' && !comment.trim()) {
			problem = t('approval.commentRequired');
			return;
		}
		return send(`/waits/${wait?.id}`, { ...body, comment: comment.trim() });
	}
	/** The run ends here: nobody has to answer it. */
	const stop = () => send(`/executions/${encodeURIComponent(execution)}/stop`);
	async function send(path: string, body?: object) {
		busy = true;
		problem = '';
		try {
			await api.post(wsPath(path), body);
			wait = null; // the canvas shows how the run goes on
		} catch (e) {
			problem = e instanceof ApiError ? e.message : t('error.generic');
		} finally {
			busy = false;
		}
	}
	function copy() {
		navigator.clipboard.writeText(wait?.links?.resumeUrl ?? '');
		toast.success(t('Copied'));
	}
</script>

{#if wait}
	<section
		class="grid shrink-0 gap-2.5 border-b border-warning/40 bg-warning/10 px-4 py-3 text-[13px]"
		aria-label={t('status.waiting')}
	>
		<div class="flex items-start gap-2">
			<Hourglass class="mt-0.5 size-4 shrink-0 text-warning" />
			<div class="grid min-w-0 gap-1 [overflow-wrap:anywhere]">
				{#if wait.kind === 'approval'}
					<p class="font-medium">{wait.info.title || t('approval.title')}</p>
					{#if wait.info.message}
						<p class="max-h-32 overflow-y-auto whitespace-pre-line">{wait.info.message}</p>
					{/if}
					{#if wait.deadline}
						<p class="text-xs text-muted-foreground">{t('approval.until', { at: when(wait.deadline) })}</p>
					{/if}
				{:else if wait.kind === 'webhook'}
					<p class="font-medium">{t(wait.links ? 'wait.webhook' : 'wait.webhook.member')}</p>
				{:else}
					<p class="font-medium">
						{wait.deadline ? t('wait.until', { at: when(wait.deadline) }) : t('status.waiting')}
					</p>
				{/if}
			</div>
		</div>
		{#if wait.kind === 'webhook' && wait.links}
			<InputGroup.Root class="bg-background">
				<InputGroup.Input
					readonly
					value={wait.links.resumeUrl}
					class="font-mono text-xs"
					aria-label={t('hook.address')}
				/>
				<InputGroup.Addon align="inline-end">
					<InputGroup.Button size="icon-xs" onclick={copy} aria-label={t('Copy')}>
						<Copy />
					</InputGroup.Button>
				</InputGroup.Addon>
			</InputGroup.Root>
		{/if}
		{#if can('edit')}
			{#if wait.kind === 'approval' && wait.info.comment !== 'none'}
				<Textarea
					rows={1}
					class="min-h-9 bg-background"
					placeholder={wait.info.comment === 'required'
						? t('approval.comment')
						: t('wait.comment')}
					aria-label={t('approval.comment')}
					bind:value={comment}
				/>
			{/if}
			{#if problem}<p class="text-xs text-destructive" role="alert">{problem}</p>{/if}
			<div class="flex flex-wrap justify-end gap-2">
				<Button size="sm" variant="ghost" class="mr-auto max-sm:h-10" disabled={busy} onclick={stop}>
					<Square data-icon="inline-start" class="fill-current" />{t('wait.stop')}
				</Button>
				{#if wait.kind === 'approval'}
					<Button size="sm" variant="outline" class="max-sm:h-10" disabled={busy} onclick={() => answer({ decision: 'rejected' })}>
						<X data-icon="inline-start" />{wait.info.rejectLabel || t('approval.reject')}
					</Button>
					<Button size="sm" class="max-sm:h-10" disabled={busy} onclick={() => answer({ decision: 'approved' })}>
						<Check data-icon="inline-start" />{wait.info.approveLabel || t('approval.approve')}
					</Button>
				{:else}
					<Button size="sm" variant="outline" class="max-sm:h-10" disabled={busy} onclick={() => answer({})}>
						<FastForward data-icon="inline-start" />{t('wait.goOn')}
					</Button>
				{/if}
			</div>
		{/if}
	</section>
{/if}
