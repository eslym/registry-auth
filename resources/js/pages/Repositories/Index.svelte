<script lang="ts">
    import { Link } from '@inertiajs/svelte';
    import AppLayout from '../../layouts/AppLayout.svelte';

    type Repository = { name: string; observed_at: string };
    type Props = { repositories: Repository[] };
    let { repositories }: Props = $props();
</script>

<svelte:head>
    <title>Repositories | Registry</title>
    <meta name="description" content="Browse repositories available to your account." />
</svelte:head>

<AppLayout>
    <div class="space-y-8">
        <header>
            <p class="text-sm font-medium text-blue-700">Registry</p>
            <h1 class="mt-1 text-3xl font-semibold tracking-tight">Repositories</h1>
            <p class="mt-2 text-sm text-slate-600">Browse repository content available to you.</p>
        </header>

        <section aria-labelledby="repositories-heading">
            <div class="mb-3 flex items-end justify-between">
                <h2 id="repositories-heading" class="text-lg font-semibold">Available repositories</h2>
                <p class="text-sm text-slate-500">{repositories.length} {repositories.length === 1 ? 'repository' : 'repositories'}</p>
            </div>
            {#if repositories.length === 0}
                <div class="rounded-lg border border-dashed border-slate-300 bg-white p-8 text-center">
                    <p class="font-medium text-slate-800">No repositories to show</p>
                    <p class="mt-1 text-sm text-slate-600">Repositories appear here when content is available to your account.</p>
                </div>
            {:else}
                <ul class="divide-y divide-slate-200 overflow-hidden rounded-lg border border-slate-200 bg-white shadow-sm">
                    {#each repositories as repository (repository.name)}
                        <li>
                            <Link href={`/repositories/${encodeURIComponent(repository.name)}`} class="flex flex-col gap-2 px-5 py-4 hover:bg-slate-50 focus:outline-2 focus:outline-offset-[-2px] focus:outline-blue-700 sm:flex-row sm:items-center sm:justify-between">
                                <span class="font-medium text-slate-900">{repository.name}</span>
                                <span class="text-sm text-slate-500">Observed <time datetime={repository.observed_at}>{repository.observed_at}</time></span>
                            </Link>
                        </li>
                    {/each}
                </ul>
            {/if}
        </section>
    </div>
</AppLayout>
