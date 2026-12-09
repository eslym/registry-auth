<script lang="ts">
    import { useForm } from '@inertiajs/svelte';
    import AppLayout from '../../../layouts/AppLayout.svelte';

    type Props = {
        blocked: boolean;
        ready: boolean;
        actor: string;
        outcome: string;
        updated_at_unix: number;
    };

    let { blocked, ready, actor, outcome, updated_at_unix }: Props = $props();
    const form = useForm({ action: '' as 'block' | 'recover' | 'gc' | '' });

    const canRecover = $derived(blocked && (ready || outcome === 'failed'));

    function submit(action: 'block' | 'recover' | 'gc') {
        form.action = action;
        form.post('/admin/maintenance');
    }

    const updatedAt = $derived(updated_at_unix > 0 ? new Date(updated_at_unix * 1000) : null);
</script>

<svelte:head>
    <title>Maintenance | Registry</title>
</svelte:head>

<AppLayout>
    <div class="space-y-8">
        <header>
            <p class="text-sm font-medium text-blue-700">Administration</p>
            <h1 class="mt-1 text-3xl font-semibold tracking-tight">Maintenance</h1>
            <p class="mt-2 text-sm text-slate-600">Control whether registry changes are allowed.</p>
        </header>

        <section aria-labelledby="maintenance-state" class="rounded-lg border border-slate-200 bg-white p-5 shadow-sm">
            <div class="flex flex-wrap items-start justify-between gap-4">
                <div>
                    <h2 id="maintenance-state" class="text-lg font-semibold">Current state</h2>
                    <p class={`mt-2 inline-flex rounded-full px-3 py-1 text-sm font-medium ${blocked ? 'bg-amber-100 text-amber-900' : 'bg-emerald-100 text-emerald-900'}`}>
                        {blocked ? 'Changes are blocked' : 'Changes are allowed'}
                    </p>
                    <p class="mt-3 text-sm text-slate-600">{ready ? 'The registry is ready.' : 'The registry is not ready.'}</p>
                </div>
            </div>
            <dl class="mt-5 grid gap-4 border-t border-slate-100 pt-4 text-sm sm:grid-cols-3">
                <div><dt class="text-slate-500">Last changed by</dt><dd class="mt-1 font-medium">{actor || '—'}</dd></div>
                <div><dt class="text-slate-500">Result</dt><dd class="mt-1 font-medium">{outcome || '—'}</dd></div>
                <div>
                    <dt class="text-slate-500">Last changed</dt>
                    <dd class="mt-1 font-medium">
                        {#if updatedAt}
                            <time datetime={updatedAt.toISOString()}>{updatedAt.toLocaleString()}</time>
                        {:else}
                            —
                        {/if}
                    </dd>
                </div>
            </dl>
        </section>

        <section aria-labelledby="maintenance-actions" class="rounded-lg border border-slate-200 bg-white p-5 shadow-sm">
            <h2 id="maintenance-actions" class="text-lg font-semibold">Maintenance controls</h2>
            <p class="mt-1 text-sm text-slate-600">Garbage collection blocks changes until you explicitly recover the registry.</p>
            <div class="mt-4 flex flex-wrap gap-3">
                <button type="button" onclick={() => submit('gc')} disabled={form.processing || !ready} class="rounded-md bg-blue-700 px-4 py-2 text-sm font-medium text-white hover:bg-blue-800 focus:outline-2 focus:outline-offset-2 focus:outline-blue-700 disabled:cursor-not-allowed disabled:opacity-60">
                    {form.processing && form.action === 'gc' ? 'Collecting…' : 'Run garbage collection'}
                </button>
                {#if !blocked}
                    <button type="button" onclick={() => submit('block')} disabled={form.processing || !ready} class="rounded-md bg-amber-700 px-4 py-2 text-sm font-medium text-white hover:bg-amber-800 focus:outline-2 focus:outline-offset-2 focus:outline-amber-700 disabled:cursor-not-allowed disabled:opacity-60">
                        {form.processing && form.action === 'block' ? 'Blocking…' : 'Block changes'}
                    </button>
                {:else}
                    <button type="button" onclick={() => submit('recover')} disabled={form.processing || !canRecover} class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 focus:outline-2 focus:outline-offset-2 focus:outline-slate-900 disabled:cursor-not-allowed disabled:opacity-60">
                        {form.processing && form.action === 'recover' ? 'Recovering…' : 'Allow changes'}
                    </button>
                {/if}
            </div>
            {#if blocked && outcome === 'failed'}
                <p class="mt-3 text-sm text-amber-800">The registry remains blocked. Recovery waits for active changes and writes to finish.</p>
            {:else if blocked && outcome === 'draining' && !ready}
                <p class="mt-3 text-sm text-amber-800">Wait for active changes to finish before recovering.</p>
            {:else if !ready}
                <p class="mt-3 text-sm text-amber-800">Wait for the registry to be ready before blocking changes.</p>
            {/if}
            {#if form.errors.action}
                <p role="alert" class="mt-3 text-sm text-red-700">{form.errors.action}</p>
            {/if}
        </section>
    </div>
</AppLayout>
