<script lang="ts">
    import { Link } from '@inertiajs/svelte';
    import AppLayout from '../../layouts/AppLayout.svelte';

    type Repository = { name: string; observed_at: string };
    type Tag = { tag: string; digest: string };
    type Manifest = {
        digest: string;
        media_type: string;
        size: number;
        authored_at: string | null;
        observed_at: string;
        platforms: string[];
    };
    type Props = { repository: Repository; tags: Tag[]; manifests: Manifest[] };
    let { repository, tags, manifests }: Props = $props();
</script>

<svelte:head>
    <title>{repository.name} | Repositories | Registry</title>
    <meta name="description" content={`Tags and manifests in ${repository.name}.`} />
</svelte:head>

<AppLayout>
    <div class="space-y-8">
        <header>
            <Link href="/repositories" class="text-sm font-medium text-blue-700 hover:text-blue-900">← Repositories</Link>
            <p class="mt-5 text-sm font-medium text-blue-700">Repository</p>
            <h1 class="mt-1 break-all text-3xl font-semibold tracking-tight">{repository.name}</h1>
            <p class="mt-2 text-sm text-slate-600">Last observed <time datetime={repository.observed_at}>{repository.observed_at}</time></p>
        </header>

        <section aria-labelledby="tags-heading">
            <div class="mb-3 flex items-end justify-between">
                <h2 id="tags-heading" class="text-lg font-semibold">Tags</h2>
                <p class="text-sm text-slate-500">{tags.length} {tags.length === 1 ? 'tag' : 'tags'}</p>
            </div>
            {#if tags.length === 0}
                <div class="rounded-lg border border-dashed border-slate-300 bg-white p-6 text-sm text-slate-600">This repository has no observed tags. Digests may still be available below.</div>
            {:else}
                <div class="overflow-x-auto rounded-lg border border-slate-200 bg-white shadow-sm">
                    <table class="w-full min-w-[520px] text-left text-sm">
                        <caption class="sr-only">Tags in {repository.name}</caption>
                        <thead class="bg-slate-50 text-xs uppercase tracking-wide text-slate-600">
                            <tr><th scope="col" class="px-4 py-3">Tag</th><th scope="col" class="px-4 py-3">Manifest digest</th></tr>
                        </thead>
                        <tbody class="divide-y divide-slate-200">
                            {#each tags as item (item.tag)}
                                <tr>
                                    <th scope="row" class="px-4 py-3 font-medium text-slate-900">{item.tag}</th>
                                    <td class="break-all px-4 py-3 font-mono text-xs text-slate-600">{item.digest}</td>
                                </tr>
                            {/each}
                        </tbody>
                    </table>
                </div>
            {/if}
        </section>

        <section aria-labelledby="manifests-heading">
            <div class="mb-3 flex items-end justify-between">
                <h2 id="manifests-heading" class="text-lg font-semibold">Manifests</h2>
                <p class="text-sm text-slate-500">{manifests.length} {manifests.length === 1 ? 'manifest' : 'manifests'}</p>
            </div>
            {#if manifests.length === 0}
                <div class="rounded-lg border border-dashed border-slate-300 bg-white p-6 text-sm text-slate-600">No manifests have been observed in this repository.</div>
            {:else}
                <div class="space-y-4">
                    {#each manifests as manifest (manifest.digest)}
                        <article class="rounded-lg border border-slate-200 bg-white p-5 shadow-sm">
                            <h3 class="break-all font-mono text-sm font-semibold text-slate-900">{manifest.digest}</h3>
                            <dl class="mt-4 grid gap-x-8 gap-y-3 text-sm sm:grid-cols-2">
                                <div><dt class="text-xs font-medium uppercase tracking-wide text-slate-500">Media type</dt><dd class="mt-1 break-all font-mono text-xs text-slate-700">{manifest.media_type}</dd></div>
                                <div><dt class="text-xs font-medium uppercase tracking-wide text-slate-500">Size</dt><dd class="mt-1 text-slate-700">{manifest.size.toLocaleString()} bytes</dd></div>
                                <div><dt class="text-xs font-medium uppercase tracking-wide text-slate-500">Authored</dt><dd class="mt-1 text-slate-700">{#if manifest.authored_at}<time datetime={manifest.authored_at}>{manifest.authored_at}</time>{:else}<span>Not provided</span>{/if}</dd></div>
                                <div><dt class="text-xs font-medium uppercase tracking-wide text-slate-500">Observed</dt><dd class="mt-1 text-slate-700"><time datetime={manifest.observed_at}>{manifest.observed_at}</time></dd></div>
                                <div class="sm:col-span-2">
                                    <dt class="text-xs font-medium uppercase tracking-wide text-slate-500">Available platforms</dt>
                                    <dd class="mt-1 text-slate-700">{#if manifest.platforms.length > 0}{manifest.platforms.join(', ')}{:else}<span>Platform details unavailable</span>{/if}</dd>
                                </div>
                            </dl>
                        </article>
                    {/each}
                </div>
            {/if}
        </section>
    </div>
</AppLayout>
