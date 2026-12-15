<script lang="ts">
	import LegalPage from '#lib/legal/LegalPage.svelte';
	import { terms } from '#lib/legal/texts.js';
	import { t } from '#lib/i18n/index.svelte.js';
</script>

<LegalPage docs={terms} other={{ href: '/legal/privacy', label: t('Privacy and cookies') }} />
