<script lang="ts" module>
	export { default as layout } from '$lib/layouts/MainLayout.svelte';
</script>

<script lang="ts">
	import type { PageProps } from '@inertiajs/core';

	let { auth, appName }: PageProps & { auth: { user: { name: string; email: string } } } = $props();
</script>

<svelte:head>
	<title>Dashboard | {appName}</title>
	<meta name="description" content="Registry administration dashboard" />
</svelte:head>

<section class="mb-10">
	<p class="text-sm font-medium tracking-wider text-blue-700 uppercase">Registry</p>
	<h1 class="mt-2 text-3xl font-semibold tracking-tight">Welcome back, {auth.user.name}</h1>
	<p class="mt-2 text-slate-600">Your browser session is active.</p>
</section>
<article
	class="rounded-xl border border-slate-200 bg-white p-6 shadow-sm dark:border-slate-700 dark:bg-slate-900"
>
	<h2 class="text-lg font-semibold">Account</h2>
	<p class="mt-2 text-sm text-slate-600 dark:text-slate-300">Signed in as {auth.user.email}</p>
</article>
