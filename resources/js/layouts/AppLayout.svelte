<script lang="ts">
    import { onMount } from 'svelte';
    import { Link, usePage } from '@inertiajs/svelte';
    import type { Snippet } from 'svelte';

    let { children }: { children: Snippet } = $props();
    const page = usePage<{ auth: { user: { name: string; email: string; administrator: boolean } | null }; flash: Record<string, unknown> }>();
    let dark = $state(false);

    onMount(() => {
        dark = localStorage.getItem('registry-theme') === 'dark';
        document.documentElement.classList.toggle('dark', dark);
    });

    function toggleTheme() {
        dark = !dark;
        localStorage.setItem('registry-theme', dark ? 'dark' : 'light');
        document.documentElement.classList.toggle('dark', dark);
    }
</script>

<div class={['min-h-screen bg-slate-50 text-slate-900 transition-colors', { dark }]}>
    <header class="border-b border-slate-200 bg-white dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100">
        <div class="mx-auto flex max-w-5xl items-center justify-between px-6 py-4">
            <Link href="/dashboard" class="flex items-center gap-3 text-lg font-semibold tracking-tight">
                <img src="/favicon.ico" alt="" class="h-8 w-8" />
                <span>Registry</span>
            </Link>
            {#if page.props.auth?.user}
                <nav aria-label="Main navigation" class="flex items-center gap-3 text-sm">
                    <Link href="/dashboard" class="rounded-md px-3 py-2 hover:bg-slate-100 dark:hover:bg-slate-800">Home</Link>
                    <Link href="/repositories" class="rounded-md px-3 py-2 hover:bg-slate-100 dark:hover:bg-slate-800">Repositories</Link>
                    <Link href="/profile/tokens" class="rounded-md px-3 py-2 hover:bg-slate-100 dark:hover:bg-slate-800">Personal access tokens</Link>
                    <Link href="/profile/password" class="rounded-md px-3 py-2 hover:bg-slate-100 dark:hover:bg-slate-800">Change password</Link>
                    {#if page.props.auth.user.administrator}
                        <Link href="/admin/users" class="rounded-md px-3 py-2 hover:bg-slate-100 dark:hover:bg-slate-800">Users</Link>
                        <Link href="/admin/groups" class="rounded-md px-3 py-2 hover:bg-slate-100 dark:hover:bg-slate-800">Groups</Link>
                        <Link href="/admin/maintenance" class="rounded-md px-3 py-2 hover:bg-slate-100 dark:hover:bg-slate-800">Maintenance</Link>
                        <Link href="/admin/anonymous-access" class="rounded-md px-3 py-2 hover:bg-slate-100 dark:hover:bg-slate-800">Anonymous access</Link>
                        <Link href="/admin/audit" class="rounded-md px-3 py-2 hover:bg-slate-100 dark:hover:bg-slate-800">Security audit</Link>
                        <Link href="/admin/maintenance" class="rounded-md px-3 py-2 hover:bg-slate-100 dark:hover:bg-slate-800">Maintenance</Link>
                    {/if}
                    <span class="hidden text-slate-600 sm:inline dark:text-slate-300">{page.props.auth.user.name}</span>
                    <button type="button" onclick={toggleTheme} aria-label={dark ? 'Use light theme' : 'Use dark theme'} class="rounded-md border border-slate-300 px-3 py-1.5 hover:bg-slate-50 dark:border-slate-600 dark:hover:bg-slate-800">
                        {dark ? '☀' : '☾'}<span class="sr-only">Toggle theme</span>
                    </button>
                    <Link href="/logout" method="post" as="button" class="rounded-md border border-slate-300 px-3 py-1.5 hover:bg-slate-50 dark:border-slate-600 dark:hover:bg-slate-800">Sign out</Link>
                </nav>
            {/if}
        </div>
    </header>
    {#if typeof page.flash?.notification === 'string'}
        <div role="status" class="mx-auto mt-5 max-w-6xl rounded-md border border-emerald-200 bg-emerald-50 px-4 py-3 text-sm text-emerald-900">
            {page.flash.notification}
        </div>
    {/if}
    <main class="mx-auto max-w-5xl px-6 py-10">
        {@render children()}
    </main>
</div>
