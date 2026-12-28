<script lang="ts">
	import {
		GitPullRequestArrow,
		ShieldAlert,
		KeyRound,
		MessageCircleQuestion,
		Server,
		Table2
	} from '@lucide/svelte';
	import { Toggle } from '#lib/components/ui/toggle/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { Interaction } from '#lib/types.js';
	import { nodeType } from '#lib/session.svelte.js';
	import { getChat } from '#lib/assistant/context.js';
	import CredentialForm from './CredentialForm.svelte';

	type Answer = { approved: boolean; answers?: Record<string, unknown>; message?: string };
	let {
		it,
		onresolve
	}: {
		it: Interaction;
		/** who answers it (default: the editor's assistant conversation) */
		onresolve?: (it: Interaction, answer: Answer) => Promise<void> | void;
	} = $props();
	const conv = getChat();
	const resolve = (it: Interaction, answer: Answer) =>
		onresolve ? onresolve(it, answer) : conv?.resolve(it, answer);
	let feedback = $state('');
	let answers = $state<Record<string, string | string[]>>({});

	const Icon = $derived(
		{
			patch: GitPullRequestArrow,
			run: ShieldAlert,
			credential: KeyRound,
			question: MessageCircleQuestion,
			infra: Server,
			table: Table2
		}[it.kind]
	);
	// Changed lines of an infrastructure file, with two lines around them;
	// null marks skipped unchanged lines.
	const diff = $derived.by(() => {
		const lines = it.diff ?? [];
		const near = (i: number) =>
			lines.slice(Math.max(0, i - 2), i + 3).some((l) => !l.startsWith('  '));
		const out: (string | null)[] = [];
		lines.forEach((l, i) => {
			if (near(i)) out.push(l);
			else if (out.at(-1) !== null) out.push(null);
		});
		return out;
	});
	const opsCount = $derived(Array.isArray(it.operations) ? it.operations.length : 0);
	// What there is to know before saying yes, a line for each: the steps a
	// change adds, changes and takes out; the ones a test makes act, and those
	// where the assistant answers for whoever would be asked.
	const facts = $derived.by(() => {
		const out = (['added', 'changed', 'removed'] as const).map((kind) => ({
			label: t('ask.steps.' + kind),
			names: it.steps?.[kind] ?? []
		}));
		for (const risk of ['destructive', 'write'] as const)
			out.push({
				label: t('risk.' + risk),
				names: (it.acts ?? [])
					.filter((a) => a.risk === risk)
					.map((a) => {
						const kind = nodeType(a.type)?.displayName;
						return kind && kind !== a.step ? `${a.step} (${kind})` : a.step;
					})
			});
		out.push({
			label: t('ask.answers'),
			names: (it.answers ?? []).map((a) => `${a.step} (${t('ask.answers.' + a.answer)})`)
		});
		return out.filter((f) => f.names.length);
	});

	function toggle(q: string, opt: string, multi?: boolean) {
		if (!multi) {
			answers[q] = opt;
			return;
		}
		const cur = new Set((answers[q] as string[]) ?? []);
		cur.has(opt) ? cur.delete(opt) : cur.add(opt);
		answers[q] = [...cur];
	}
	const complete = $derived(
		(it.questions ?? []).every((q) => {
			const a = answers[q.id];
			return Array.isArray(a) ? a.length > 0 : !!a?.toString().trim();
		})
	);
</script>

<div
	class="overflow-hidden rounded-xl border border-agent/50 bg-card shadow-[0_0_0_4px_var(--agent-soft)]"
>
	<div class="flex items-start gap-2.5 px-3.5 pt-3">
		<Icon class="mt-0.5 size-4 shrink-0 text-agent" />
		<div class="min-w-0 text-[13px]">
			<div class="font-medium [overflow-wrap:anywhere]">
				{it.kind === 'table'
					? t('ask.table', { name: it.table ?? '' })
					: it.workflow
						? t(`ask.${it.kind}.of`, { name: it.workflow.name })
						: t('ask.' + it.kind)}
			</div>
			{#if it.kind === 'patch'}
				<div class="mt-1 text-muted-foreground [overflow-wrap:anywhere]">
					{it.summary}
					{#if !facts.length}<span class="text-xs">({opsCount} {t('changes')})</span>{/if}
				</div>
			{:else if it.kind === 'credential'}
				<div class="mt-1 text-muted-foreground">{it.reason}</div>
			{:else if it.kind === 'infra'}
				<div class="mt-1 text-muted-foreground">{it.summary}</div>
			{:else if it.kind === 'table'}
				<div class="mt-1 text-muted-foreground [overflow-wrap:anywhere]">
					{t('ask.table.d', { columns: (it.columns ?? []).join(', '), n: it.rows ?? 0 })}
				</div>
			{/if}
			{#if facts.length}
				<dl class="mt-1.5 grid gap-0.5 text-xs text-muted-foreground [overflow-wrap:anywhere]">
					{#each facts as f (f.label)}
						<div>
							<dt class="inline">{f.label}:</dt>
							<dd class="inline text-foreground">{f.names.join(', ')}</dd>
						</div>
					{/each}
				</dl>
			{/if}
		</div>
	</div>
	{#if it.kind === 'infra' && diff.length}
		<pre
			class="mx-3.5 mt-2.5 max-h-56 overflow-auto rounded-md bg-muted py-2 font-mono text-[11px] leading-relaxed">{#each diff as l}{#if l === null}<span
						class="block px-2.5 text-muted-foreground">…</span
					>{:else}<span
						class={[
							'block px-2.5 whitespace-pre',
							l.startsWith('+') && 'bg-success/15 text-success',
							l.startsWith('-') && 'bg-destructive/10 text-destructive'
						]}>{l}</span
					>{/if}{/each}</pre>
	{/if}

	<div class="px-3.5 pt-3 pb-3.5">
		{#if it.kind === 'question'}
			<div class="grid gap-4">
				{#each it.questions ?? [] as q}
					<div class="grid gap-2">
						<div class="text-[13px]">{q.question}</div>
						{#if q.options?.length}
							<div class="flex flex-wrap gap-1.5" role="group" aria-label={q.question}>
								{#each q.options as o}
									{@const on = Array.isArray(answers[q.id])
										? (answers[q.id] as string[]).includes(o)
										: answers[q.id] === o}
									<Toggle
										size="sm"
										variant="outline"
										pressed={on}
										onPressedChange={() => toggle(q.id, o, q.multiSelect)}
										class="h-auto min-h-7 max-w-full rounded-full max-sm:min-h-10 max-sm:px-3.5 px-2.5 py-1 text-left text-xs whitespace-normal data-[state=on]:border-agent data-[state=on]:bg-agent-soft data-[state=on]:text-agent-foreground"
									>
										{o}
									</Toggle>
								{/each}
							</div>
						{/if}
						<Input
							aria-label={q.question}
							placeholder={q.placeholder || (q.options?.length ? t('ask.other') : '')}
							value={typeof answers[q.id] === 'string' &&
							!q.options?.includes(answers[q.id] as string)
								? answers[q.id]
								: ''}
							oninput={(e) => (answers[q.id] = e.currentTarget.value)}
							onkeydown={(e) => {
								if (e.key === 'Enter' && !e.isComposing && complete) {
									e.preventDefault();
									resolve(it, { approved: true, answers: $state.snapshot(answers) });
								}
							}}
						/>
					</div>
				{/each}
				<div class="flex justify-end gap-2">
					<Button size="sm" variant="ghost" class="max-sm:h-10" onclick={() => resolve(it, { approved: false })}>
						{t('Skip')}
					</Button>
					<Button
						size="sm"
						class="max-sm:h-10"
						disabled={!complete}
						onclick={() => resolve(it, { approved: true, answers: $state.snapshot(answers) })}
					>
						{t('Answer')}
					</Button>
				</div>
			</div>
		{:else if it.kind === 'credential'}
			<CredentialForm
				type={it.credentialType}
				name={it.name}
				oncreated={(c) => resolve(it, { approved: true, answers: { credentialId: c.id } })}
				oncancel={() => resolve(it, { approved: false })}
			/>
		{:else}
			<Input
				placeholder={t('Feedback (optional)')}
				aria-label={t('Feedback (optional)')}
				bind:value={feedback}
			/>
			<div class="mt-2.5 flex justify-end gap-2">
				<Button
					size="sm"
					variant="ghost"
					class="max-sm:h-10"
					onclick={() => resolve(it, { approved: false, message: feedback })}
				>
					{t('Reject')}
				</Button>
				<Button size="sm" class="max-sm:h-10" onclick={() => resolve(it, { approved: true, message: feedback })}>
					{it.kind === 'run' ? t('Allow run') : t('Approve')}
				</Button>
			</div>
		{/if}
	</div>
</div>
