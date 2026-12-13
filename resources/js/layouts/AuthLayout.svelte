<script lang="ts">
	let { children } = $props();
</script>

<main class="flex min-h-dvh w-full items-center justify-center px-4 py-16">
	{@render children?.()}
</main>
