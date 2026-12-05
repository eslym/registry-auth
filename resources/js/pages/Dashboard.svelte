<script lang="ts">
    import AppLayout from '../layouts/AppLayout.svelte';
    import { Link } from '@inertiajs/svelte';

    let { auth }: { auth: { user: { name: string; email: string } } } = $props();
</script>

<svelte:head>
    <title>Dashboard | Registry</title>
    <meta name="description" content="Registry administration dashboard" />
</svelte:head>

<AppLayout>
    <section class="mb-8">
        <p class="text-sm font-medium text-blue-700">Overview</p>
        <h1 class="mt-2 text-3xl font-semibold tracking-tight">Welcome, {auth.user.name}</h1>
        <p class="mt-2 text-slate-600">Manage your registry and account access.</p>
    </section>
    <div class="grid gap-5 sm:grid-cols-2">
        <article class="rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
            <h2 class="text-lg font-semibold">Users</h2>
            <p class="mt-2 text-sm text-slate-600">Manage accounts and enrollment access.</p>
            <Link href="/users" class="mt-5 inline-flex rounded-md bg-slate-900 px-4 py-2 text-sm text-white">View users</Link>
        </article>
        <article class="rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
            <h2 class="text-lg font-semibold">Groups</h2>
            <p class="mt-2 text-sm text-slate-600">Organize registry access by group.</p>
            <Link href="/groups" class="mt-5 inline-flex rounded-md bg-slate-900 px-4 py-2 text-sm text-white">View groups</Link>
        </article>
    </div>
</AppLayout>
