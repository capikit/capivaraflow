<script lang="ts">
	// What publishing a workflow changes in the infrastructure, asked before
	// the publish: each resource its steps declare (or no longer declare),
	// and the fields that change. What lost its step stays; a container can
	// be turned off with the publish.
	import { t } from '#lib/i18n/index.svelte.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import type { Outcome } from './kinds.js';

	let {
		open = $bindable(false),
		outcomes,
		busy = false,
		onconfirm,
		onclose
	}: { open?: boolean; outcomes: Outcome[]; busy?: boolean; onconfirm: (turnOff: string[]) => void; onclose?: () => void } = $props();

	const tone: Record<Outcome['action'], 'default' | 'secondary' | 'destructive' | 'outline'> = {
		created: 'default',
		updated: 'secondary',
		deleted: 'destructive',
		released: 'outline',
		unchanged: 'outline'
	};
	const changed = $derived(outcomes.filter((o) => o.action !== 'unchanged'));
	const same = $derived(outcomes.length - changed.length);
	// Containers with no step any more that the person chose to turn off.
	let off = $state<string[]>([]);
	const choose = (name: string, on: boolean) => (off = on ? [...off, name] : off.filter((n) => n !== name));
</script>

<Dialog.Root bind:open onOpenChange={(v) => !v && onclose?.()}>
	<Dialog.Content class="flex max-h-[92dvh] flex-col sm:max-w-2xl">
		<Dialog.Header>
			<Dialog.Title>{t('infra.plan.title')}</Dialog.Title>
			<Dialog.Description>{t('infra.plan.description')}</Dialog.Description>
		</Dialog.Header>
		<ul class="min-h-0 flex-1 divide-y overflow-auto rounded-md border" data-testid="infra-plan">
			{#each changed as o (o.kind + '/' + o.name)}
				<li class="flex flex-col gap-1 px-3 py-2.5">
					<div class="flex flex-wrap items-center gap-2">
						<Badge variant={tone[o.action]}>{t('infra.plan.' + o.action)}</Badge>
						<span class="text-xs text-muted-foreground">{t('kind.' + o.kind)}</span>
						<span class="font-medium break-all">{o.name}</span>
					</div>
					{#if o.action === 'updated' && o.changes?.length}
						<p class="text-xs text-muted-foreground">
							{t('infra.plan.fields', { fields: o.changes.map((c) => c.field).join(', ') })}
						</p>
					{:else if o.action === 'released'}
						{#if o.kind === 'container'}
							<p class="text-xs text-muted-foreground">{t('infra.plan.containerStays')}</p>
							<div class="flex items-center gap-2 pt-1">
								<Checkbox id="off-{o.name}" checked={off.includes(o.name)} onCheckedChange={(v) => choose(o.name, v === true)} />
								<Label for="off-{o.name}" class="text-sm font-normal">{t('infra.plan.turnOff')}</Label>
							</div>
						{:else}
							<p class="text-xs text-muted-foreground">{t('infra.plan.releasedHelp')}</p>
						{/if}
					{/if}
				</li>
			{/each}
		</ul>
		{#if same}
			<p class="text-xs text-muted-foreground">{t('infra.plan.same', { n: same })}</p>
		{/if}
		<Dialog.Footer class="gap-2">
			<Button variant="outline" onclick={() => { open = false; onclose?.(); }}>{t('Cancel')}</Button>
			<Button disabled={busy} onclick={() => onconfirm(off)}>{t('Publish')}</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
