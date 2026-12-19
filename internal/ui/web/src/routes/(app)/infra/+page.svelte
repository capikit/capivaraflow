<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { DEFAULT_KIND } from '#lib/infra/sections.js';

	// The page lives at /infra/<kind>; /infra (and the older ?tab= links)
	// go there.
	onMount(() => {
		const tab = page.url.searchParams.get('tab');
		goto(`/infra/${tab && /^[a-z]+$/.test(tab) ? tab : DEFAULT_KIND}`, { replaceState: true });
	});
</script>
