<script lang="ts">
	import logo from '#lib/assets/logo.png';

	let { class: className = '' }: { class?: string } = $props();
</script>

<!-- The capybara mark: the mascot's head in profile, the same in every place the
     product shows itself (this bar, the tab, the app icon, the README). Its dark
     outline reads on the light and the dark theme alike. Made from
     brand/mascot by brand/tools/build.py; see brand/README.md. -->
<img src={logo} alt="" class={className} aria-hidden="true" />
