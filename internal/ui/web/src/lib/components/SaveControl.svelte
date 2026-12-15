<script lang="ts">
	import { Save, Check } from '@lucide/svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import Tip from '#lib/components/Tip.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { autosave, setAutosave } from '#lib/autosave.svelte.js';

	// The saving controls of an editor: a switch for saving on its own and a
	// button to save now. With auto-save on, the button only says where things
	// stand; with it off, it is how changes reach the server (also Ctrl+S).
	let {
		unsaved,
		saving = false,
		failed = false,
		onsave
	}: { unsaved: boolean; saving?: boolean; failed?: boolean; onsave: () => void } = $props();

	const mode = $derived(saving ? 'saving' : failed ? 'failed' : unsaved ? 'unsaved' : 'saved');

	function toggle(on: boolean) {
		setAutosave(on);
		if (on && unsaved) onsave();
	}
</script>

<div class="flex items-center gap-1">
	<Tip text={autosave.on ? t('autosave.on.hint') : t('autosave.off.hint')}>
		{#snippet trigger(tip)}<label class="flex h-8 items-center gap-2 rounded-md px-1.5 text-[13px] text-muted-foreground" {...tip}>
				<Switch size="sm" checked={autosave.on} onCheckedChange={toggle} aria-label={t('Auto-save')} />
				<span class="hidden whitespace-nowrap xl:inline">{t('Auto-save')}</span>
			</label>{/snippet}
	</Tip>
	<Tip text={mode === 'saved' ? t('save.saved') : mode === 'saving' ? t('Saving…') : `${mode === 'failed' ? t('Not saved') + '. ' : ''}${t('Save')} (Ctrl+S)`}>
		{#snippet trigger(tip)}<span {...tip} class="relative inline-flex">
				<Button
					variant={mode === 'unsaved' || mode === 'failed' ? 'outline' : 'ghost'}
					size="icon-sm"
					disabled={mode === 'saved' || mode === 'saving'}
					onclick={onsave}
					aria-label={t('Save')}
				>
					{#if mode === 'saving'}<Spinner />{:else if mode === 'saved'}<Check class="text-muted-foreground" />{:else}<Save />{/if}
				</Button>
				{#if mode === 'unsaved' || mode === 'failed'}
					<span class="pointer-events-none absolute -top-0.5 -right-0.5 size-2 rounded-full {mode === 'failed' ? 'bg-destructive' : 'bg-agent'}"></span>
				{/if}
			</span>{/snippet}
	</Tip>
</div>
