<script lang="ts">
    import { Link } from '@inertiajs/svelte';
    import AppLayout from '../../layouts/AppLayout.svelte';

    type AuditEvent = {
        id: number;
        actor: string;
        target: string;
        event: string;
        outcome: string;
        occurred_at: number;
    };
    type Props = { events: AuditEvent[]; previousURL?: string; nextURL?: string };
    let { events, previousURL, nextURL }: Props = $props();

    function displayTime(timestamp: number) {
        const date = new Date(timestamp * 1000);
        return {
            label: date.toLocaleString(),
            iso: date.toISOString(),
        };
    }
</script>

<svelte:head>
    <title>Security audit | Registry</title>
</svelte:head>

<AppLayout>
    <div class="space-y-8">
        <header>
            <p class="text-sm font-medium text-blue-700">Administration</p>
            <h1 class="mt-1 text-3xl font-semibold tracking-tight">Security audit</h1>
            <p class="mt-2 text-sm text-slate-600">Review recent security-related activity.</p>
        </header>

        <section aria-labelledby="audit-events-heading">
            <div class="mb-3 flex items-end justify-between">
                <h2 id="audit-events-heading" class="text-lg font-semibold">Activity history</h2>
                <p class="text-sm text-slate-500">{events.length} {events.length === 1 ? 'event' : 'events'}</p>
            </div>
            {#if events.length === 0}
                <div class="rounded-lg border border-dashed border-slate-300 bg-white p-8 text-center text-sm text-slate-600">No security events to show.</div>
            {:else}
                <div class="overflow-x-auto rounded-lg border border-slate-200 bg-white shadow-sm">
                    <table class="w-full min-w-[760px] text-left text-sm">
                        <caption class="sr-only">Security audit events</caption>
                        <thead class="bg-slate-50 text-xs uppercase tracking-wide text-slate-600">
                            <tr>
                                <th scope="col" class="px-4 py-3">Time</th>
                                <th scope="col" class="px-4 py-3">Actor</th>
                                <th scope="col" class="px-4 py-3">Target</th>
                                <th scope="col" class="px-4 py-3">Event</th>
                                <th scope="col" class="px-4 py-3">Outcome</th>
                            </tr>
                        </thead>
                        <tbody class="divide-y divide-slate-200">
                            {#each events as item (item.id)}
                                {@const time = displayTime(item.occurred_at)}
                                <tr>
                                    <td class="whitespace-nowrap px-4 py-3 text-slate-600"><time datetime={time.iso}>{time.label}</time></td>
                                    <td class="px-4 py-3 font-medium">{item.actor}</td>
                                    <td class="px-4 py-3">{item.target}</td>
                                    <td class="px-4 py-3">{item.event}</td>
                                    <td class="px-4 py-3">{item.outcome}</td>
                                </tr>
                            {/each}
                        </tbody>
                    </table>
                </div>
            {/if}
            {#if previousURL || nextURL}
                <nav aria-label="Audit history pages" class="mt-4 grid grid-cols-2 items-center">
                    {#if previousURL}
                        <Link href={previousURL} class="rounded-md border border-slate-300 px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 focus:outline-2 focus:outline-offset-2 focus:outline-blue-700">
                            Previous events
                        </Link>
                    {/if}
                    {#if nextURL}
                        <Link href={nextURL} class="col-start-2 justify-self-end rounded-md border border-slate-300 px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 focus:outline-2 focus:outline-offset-2 focus:outline-blue-700">
                            Next events
                        </Link>
                    {/if}
                </nav>
            {/if}
        </section>
    </div>
</AppLayout>
