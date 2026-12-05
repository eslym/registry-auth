<script lang="ts">
    import { Link, usePage } from '@inertiajs/svelte';
    import type { Snippet } from 'svelte';

    let { children }: { children: Snippet } = $props();
    const page = usePage<{ auth: { user: { name: string; email: string } | null }; flash: Record<string, unknown> }>();
</script>

<div class="min-h-screen bg-slate-50 text-slate-900">
    <header class="border-b border-slate-200 bg-white">
        <div class="mx-auto flex max-w-6xl items-center justify-between px-6 py-4">
            <Link href="/dashboard" class="text-lg font-semibold tracking-tight">Registry</Link>
            {#if page.props.auth?.user}
                <nav aria-label="Main navigation" class="flex items-center gap-6 text-sm">
                    <Link href="/dashboard" class="hover:text-blue-700">Dashboard</Link>
                    <span class="text-slate-600">{page.props.auth.user.name}</span>
                    <Link href="/logout" method="post" as="button" class="rounded-md border border-slate-300 px-3 py-1.5 hover:bg-slate-50">Sign out</Link>
                </nav>
            {/if}
        </div>
    </header>
    {#if typeof page.flash?.notification === 'string'}
        <div role="status" class="mx-auto mt-5 max-w-6xl rounded-md border border-emerald-200 bg-emerald-50 px-4 py-3 text-sm text-emerald-900">
            {page.flash.notification}
        </div>
    {/if}
    <main class="mx-auto max-w-6xl px-6 py-10">
        {@render children()}
    </main>
</div>
