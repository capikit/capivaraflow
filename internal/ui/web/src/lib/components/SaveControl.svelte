<script lang="ts">
	import { Save, Check, ChevronDown, CircleAlert } from '@lucide/svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import Tip from '#lib/components/Tip.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { autosave, setAutosave } from '#lib/autosave.svelte.js';
	import { cn } from '#lib/utils.js';

	// The saving controls of an editor, in words: where things stand ("Saved",
	// "Saving…", "Save") on a button that saves when there is something to
	// save, and a small menu to choose whether changes are saved on their own.
	let {
		unsaved,
		saving = false,
		failed = false,
		onsave,
		class: cls = ''
	}: { unsaved: boolean; saving?: boolean; failed?: boolean; onsave: () => void; class?: string } = $props();

	const mode = $derived(saving ? 'saving' : failed ? 'failed' : unsaved ? 'unsaved' : 'saved');
	const label = $derived(
		mode === 'saved' ? t('Saved') : mode === 'saving' ? t('Saving…') : mode === 'failed' ? t('Not saved') : t('Save')
	);

	let open = $state(false);

	function toggle(on: boolean) {
		setAutosave(on);
		if (on && unsaved) onsave();
	}
</script>

{#snippet stateIcon()}
	{#if mode === 'saving'}<Spinner />{:else if mode === 'saved'}<Check />{:else if mode === 'failed'}<CircleAlert class="text-destructive" />{:else}<Save />{/if}
{/snippet}

<div class={cn('flex shrink-0 items-center', cls)}>
	<Tip text={mode === 'saved' ? (autosave.on ? t('save.saved.auto') : t('save.saved')) : mode === 'saving' ? t('Saving…') : `${mode === 'failed' ? t('Not saved') + '. ' : ''}${t('Save')} (Ctrl+S)`}>
		{#snippet trigger(tip)}<span {...tip} class="inline-flex">
				<!-- with something to save it saves; saved on its own, it opens the choice -->
				<Button
					variant={mode === 'unsaved' || mode === 'failed' ? 'outline' : 'ghost'}
					size="sm"
					class={cn('rounded-r-none px-2 max-md:h-10 max-md:min-w-10', (mode === 'saved' || mode === 'saving') && 'text-muted-foreground disabled:opacity-100')}
					disabled={mode === 'saving' || (mode === 'saved' && !autosave.on)}
					onclick={() => (mode === 'saved' ? (open = true) : onsave())}
					aria-label={label}
				>
					{@render stateIcon()}
					<span class="hidden whitespace-nowrap md:inline">{label}</span>
				</Button>
			</span>{/snippet}
	</Tip>
	<DropdownMenu.Root bind:open>
		<DropdownMenu.Trigger>
			{#snippet child({ props })}
				<Button {...props} variant="ghost" size="sm" class="w-6 rounded-l-none px-0 text-muted-foreground max-md:h-10 max-md:min-w-10" aria-label={t('Saving options')}>
					<ChevronDown />
				</Button>
			{/snippet}
		</DropdownMenu.Trigger>
		<DropdownMenu.Content align="start" class="w-80">
			<DropdownMenu.Group>
				<DropdownMenu.Label>{t('save.how')}</DropdownMenu.Label>
				<DropdownMenu.RadioGroup value={autosave.on ? 'auto' : 'manual'} onValueChange={(v) => (toggle(v === 'auto'), (open = false))}>
					<DropdownMenu.RadioItem value="auto" class="items-start">
						<span>
							<span class="block">{t('save.auto')}</span>
							<span class="block text-xs font-normal text-muted-foreground">{t('save.auto.hint')}</span>
						</span>
					</DropdownMenu.RadioItem>
					<DropdownMenu.RadioItem value="manual" class="items-start">
						<span>
							<span class="block">{t('save.manual')}</span>
							<span class="block text-xs font-normal text-muted-foreground">{t('save.manual.hint')}</span>
						</span>
					</DropdownMenu.RadioItem>
				</DropdownMenu.RadioGroup>
			</DropdownMenu.Group>
		</DropdownMenu.Content>
	</DropdownMenu.Root>
</div>
