<script lang="ts">
	import '@xterm/xterm/css/xterm.css';
	import { Terminal } from '@xterm/xterm';
	import { FitAddon } from '@xterm/addon-fit';
	import { RotateCw } from '@lucide/svelte';
	import { wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { Button } from '#lib/components/ui/button/index.js';

	// A terminal in a running container: keys go as they are typed, over a
	// WebSocket that lives only while the sheet is open.
	let {
		open = $bindable(false),
		title,
		path
	}: { open?: boolean; title: string; path: string } = $props();
	let host = $state<HTMLDivElement>();
	let ended = $state('');
	let round = $state(0);

	$effect(() => {
		void round;
		if (!open || !path || !host) return;
		ended = '';
		const term = new Terminal({
			cursorBlink: true,
			fontSize: 13,
			fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
			theme: { background: '#0b1626', foreground: '#dbe7f5', cursor: '#7cc4ff' }
		});
		const fit = new FitAddon();
		term.loadAddon(fit);
		term.open(host);
		fit.fit();
		const socket = new WebSocket(
			location.origin.replace(/^http/, 'ws') +
				'/api/v1' +
				wsPath(path)
		);
		socket.binaryType = 'arraybuffer';
		const enc = new TextEncoder();
		const live = () => socket.readyState === WebSocket.OPEN;
		socket.onopen = () => {
			socket.send(JSON.stringify({ rows: term.rows, cols: term.cols }));
			term.focus();
		};
		socket.onmessage = (ev) => {
			if (typeof ev.data !== 'string') return term.write(new Uint8Array(ev.data));
			const m = JSON.parse(ev.data) as { type: string; code?: number; message?: string };
			if (m.type === 'exit') ended = t('infra.shell.ended', { code: m.code ?? 0 });
			else if (m.type === 'error') ended = m.message ?? t('infra.shell.closed');
		};
		socket.onclose = () => (ended ||= t('infra.shell.closed'));
		const typed = term.onData((d) => live() && socket.send(enc.encode(d)));
		const sized = term.onResize(
			({ rows, cols }) => live() && socket.send(JSON.stringify({ type: 'resize', rows, cols }))
		);
		const watch = new ResizeObserver(() => fit.fit());
		watch.observe(host);
		return () => {
			watch.disconnect();
			typed.dispose();
			sized.dispose();
			socket.close();
			term.dispose();
		};
	});
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="flex h-[85dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-5xl max-sm:h-dvh max-sm:max-h-dvh max-sm:max-w-none max-sm:rounded-none">
		<Dialog.Header class="border-b p-4 pr-12">
			<Dialog.Title>{t('Terminal')}: {title}</Dialog.Title>
			<Dialog.Description>{t('infra.shell.body')}</Dialog.Description>
		</Dialog.Header>
		<div class="min-h-0 flex-1 bg-[#0b1626] p-2">
			<div bind:this={host} class="h-full w-full"></div>
		</div>
		{#if ended}
			<div class="flex items-center gap-3 border-t p-3 text-sm">
				<span class="min-w-0 flex-1 text-muted-foreground">{ended}</span>
				<Button size="sm" variant="outline" onclick={() => round++}>
					<RotateCw data-icon="inline-start" />{t('Open again')}
				</Button>
			</div>
		{/if}
	</Dialog.Content>
</Dialog.Root>
