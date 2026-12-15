<script lang="ts">
	// Invites: single-use links an administrator hands over; whoever opens one
	// creates their own account and workspace. No e-mail is involved.
	import { onMount } from 'svelte';
	import { Copy, Link, Trash2 } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import Tip from '#lib/components/Tip.svelte';
	import type { Invite } from '#lib/types.js';

	let invites = $state<Invite[]>([]);
	let label = $state('');
	let days = $state('7');
	let link = $state('');
	const err = (e: unknown) => toast.error(e instanceof ApiError ? e.message : t('error.generic'));
	const stateOf = (i: Invite) => (i.usedAt ? 'used' : new Date(i.expiresAt) < new Date() ? 'expired' : 'open');

	async function load() {
		invites = await api.get<Invite[]>('/invites').catch(() => []);
	}
	onMount(load);

	async function create(e: SubmitEvent) {
		e.preventDefault();
		try {
			const r = await api.post<{ path: string }>('/invites', { label, days: Number(days) });
			link = location.origin + r.path;
			label = '';
			await load();
		} catch (e) {
			err(e);
		}
	}
	async function remove(i: Invite) {
		if (!(await confirmAction({ title: t('invite.cancel.title', { name: i.label }), action: t('Remove'), destructive: true }))) return;
		try {
			await api.del(`/invites/${i.id}`);
			await load();
		} catch (e) {
			err(e);
		}
	}
</script>

{#if link}
	<div class="mb-4 rounded-xl border border-agent/40 bg-agent-soft p-4 text-sm">
		<p>{t('invite.created')}</p>
		<div class="mt-2 flex items-center gap-2">
			<code class="min-w-0 flex-1 truncate rounded bg-background px-2 py-1.5 font-mono text-xs">{link}</code>
			<Button
				variant="outline"
				size="sm"
				onclick={() => {
					navigator.clipboard.writeText(link);
					toast.success(t('Copied'));
				}}
			>
				<Copy data-icon="inline-start" />{t('Copy')}
			</Button>
		</div>
	</div>
{/if}

{#if invites.length}
	<ul class="divide-y rounded-xl border bg-card">
		{#each invites as i (i.id)}
			{@const s = stateOf(i)}
			<li class="flex items-center gap-3 px-4 py-3 text-sm">
				<span class="min-w-0 flex-1 truncate font-medium">{i.label}</span>
				<span class="hidden truncate text-xs text-muted-foreground sm:inline">
					{#if s === 'used'}{i.usedBy}{:else if s === 'open'}{t('invite.until', { when: relTime(i.expiresAt) })}{/if}
				</span>
				<Badge variant={s === 'open' ? 'secondary' : 'outline'}>{t(`invite.state.${s}`)}</Badge>
				<Tip text={s === 'open' ? t('invite.cancel') : t('Remove')}>
					{#snippet trigger(tip)}
						<Button {...tip} variant="ghost" size="icon-sm" aria-label={t('Remove')} onclick={() => remove(i)}><Trash2 /></Button>
					{/snippet}
				</Tip>
			</li>
		{/each}
	</ul>
{/if}

<form class="mt-4 grid gap-2 sm:grid-cols-[1fr_12rem_auto]" onsubmit={create}>
	<Input placeholder={t('invite.for')} bind:value={label} required maxlength={200} />
	<OptionSelect
		bind:value={days}
		options={[1, 7, 30].map((d) => ({ value: String(d), label: t('invite.days', { n: d }) }))}
	/>
	<Button type="submit" variant="outline"><Link data-icon="inline-start" />{t('invite.new')}</Button>
</form>
