<script lang="ts">
	// Who takes part in the workspace: the role of each, adding and removing
	// them, passing the workspace on (the owner) and leaving it (the others).
	import { onMount } from 'svelte';
	import { LogOut, Plus, Trash2 } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { session, ws, wsPath, can } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import type { Role, User } from '#lib/types.js';
	import { leaveBehind } from './workspaces.js';

	type Member = { userId: string; role: Role; user?: User };

	let members = $state<Member[]>([]);
	let adding = $state({ email: '', role: 'editor' });

	const name = (m: Member) => m.user?.name || m.user?.email || '';
	const mine = (m: Member) => m.userId === session.user?.id;
	const given = $derived(['admin', 'editor', 'viewer'].map((r) => ({ value: r, label: t('role.' + r) })));
	/** An admin may be given the workspace, by its owner only. */
	const roles = (m: Member) =>
		can('workspace') && m.role === 'admin' ? [{ value: 'owner', label: t('role.owner') }, ...given] : given;

	async function load() {
		members = await api.get<Member[]>(wsPath('/members')).catch(() => []);
	}
	onMount(load);

	async function run(what: () => Promise<unknown>) {
		try {
			await what();
			return true;
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
			return false;
		} finally {
			await load();
		}
	}
	async function add(e: SubmitEvent) {
		e.preventDefault();
		if (await run(() => api.post(wsPath('/members'), adding))) adding.email = '';
	}
	async function setRole(m: Member, role: string) {
		if (role === m.role) return;
		if (role === 'owner') return passOn(m);
		await run(() => api.patch(wsPath(`/members/${m.userId}`), { role }));
	}
	async function passOn(m: Member) {
		const ok = await confirmAction({
			title: t('member.owner.title', { name: name(m) }),
			body: t('member.owner.body', { name: name(m) }),
			action: t('member.owner.action')
		});
		if (!ok || !(await run(() => api.post(wsPath('/owner'), { userId: m.userId })))) return;
		const here = ws();
		if (here) here.role = 'admin';
		toast.success(t('member.owner.done', { name: name(m) }));
	}
	async function remove(m: Member) {
		const ok = await confirmAction({
			title: t('member.remove.title', { name: name(m) }),
			body: t('member.remove.body'),
			action: t('Remove'),
			destructive: true
		});
		if (ok) await run(() => api.del(wsPath(`/members/${m.userId}`)));
	}
	async function leave() {
		const here = ws();
		if (!here) return;
		const ok = await confirmAction({
			title: t('member.leave.title', { name: here.name }),
			body: t('member.leave.body'),
			action: t('member.leave'),
			destructive: true
		});
		if (!ok) return;
		try {
			await api.post(wsPath('/leave'));
			await leaveBehind(here.id);
			toast.success(t('member.leave.done', { name: here.name }));
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		}
	}
</script>

{#if ws()?.system}
	<p class="text-sm text-muted-foreground">{t('members.system')}</p>
{:else}
	<ul class="divide-y rounded-xl border bg-card">
		{#each members as m (m.userId)}
			<li class="flex items-center gap-3 px-4 py-3">
				<div class="min-w-0 flex-1">
					<div class="flex items-center gap-2 text-sm font-medium">
						<span class="truncate">{name(m)}</span>
						{#if mine(m)}<Badge variant="secondary">{t('You')}</Badge>{/if}
					</div>
					<div class="truncate text-xs text-muted-foreground">{m.user?.email}</div>
				</div>
				{#if m.role === 'owner' || !can('members')}
					<span class="text-xs text-muted-foreground">{t('role.' + m.role)}</span>
				{:else}
					<OptionSelect
						size="sm"
						class="w-auto max-sm:data-[size=sm]:h-10"
						aria-label={t('Role')}
						options={roles(m)}
						bind:value={() => m.role, (v) => void setRole(m, v)}
					/>
				{/if}
				{#if mine(m) && m.role !== 'owner'}
					<Button variant="ghost" size="sm" class="max-sm:h-10" onclick={leave}>
						<LogOut data-icon="inline-start" />{t('member.leave')}
					</Button>
				{:else if m.role !== 'owner' && can('members')}
					<Button
						variant="ghost"
						size="icon-sm"
						class="max-sm:size-10"
						onclick={() => remove(m)}
						aria-label={t('member.remove', { name: name(m) })}
					>
						<Trash2 />
					</Button>
				{/if}
			</li>
		{/each}
	</ul>
	{#if can('members')}
		<form class="mt-4 flex flex-wrap gap-2" onsubmit={add}>
			<Input
				class="basis-full sm:max-w-xs sm:flex-1 sm:basis-auto"
				type="email"
				placeholder={t('E-mail')}
				aria-label={t('E-mail')}
				bind:value={adding.email}
				required
			/>
			<OptionSelect class="w-auto max-sm:data-[size=default]:h-10" aria-label={t('Role')} bind:value={adding.role} options={given} />
			<Button type="submit" variant="outline" class="max-sm:h-10">
				<Plus data-icon="inline-start" />{t('Add member')}
			</Button>
		</form>
	{/if}
	{#if can('workspace')}
		<p class="mt-3 text-xs text-muted-foreground">{t('member.owner.how')}</p>
	{/if}
{/if}
