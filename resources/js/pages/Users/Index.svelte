<script lang="ts">
    import { useForm } from '@inertiajs/svelte';
    import AppLayout from '../../layouts/AppLayout.svelte';
    import UserRow from './UserRow.svelte';

    type User = {
        id: number;
        name: string;
        email: string;
        administrator: boolean;
        disabled: boolean;
        enrolled: boolean;
        created_at: string;
    };
    type CurrentUser = { id: number; name: string; email: string; administrator: boolean };
    type Props = { users: User[]; currentUser: CurrentUser; invitationUrl?: string; recoveryInvitationUrl?: string };
    let { users, currentUser, invitationUrl, recoveryInvitationUrl }: Props = $props();
    let createForm = useForm({ name: '', email: '', administrator: false });
    let copied = $state(false);
    let recoveryCopied = $state(false);

    function formError(errors: object, key: string): string | undefined {
        const message: unknown = (errors as Record<string, unknown>)[key];
        return typeof message === 'string' ? message : undefined;
    }

    async function copyInvitation() {
        if (!invitationUrl) return;
        try {
            await navigator.clipboard.writeText(invitationUrl);
            copied = true;
        } catch {
            copied = false;
        }
    }

    async function copyRecoveryInvitation() {
        if (!recoveryInvitationUrl) return;
        try {
            await navigator.clipboard.writeText(recoveryInvitationUrl);
            recoveryCopied = true;
        } catch {
            recoveryCopied = false;
        }
    }

</script>

<svelte:head>
    <title>User administration | Registry</title>
</svelte:head>

<AppLayout>
    <div class="space-y-8">
        <header>
            <p class="text-sm font-medium text-blue-700">Administration</p>
            <h1 class="mt-1 text-3xl font-semibold tracking-tight">Users</h1>
            <p class="mt-2 text-sm text-slate-600">Create accounts, manage access, and issue one-time enrollment invitations.</p>
        </header>

        {#if invitationUrl}
            <section class="rounded-lg border border-emerald-200 bg-emerald-50 p-5" aria-labelledby="invitation-heading">
                <h2 id="invitation-heading" class="font-semibold text-emerald-950">One-time invitation URL</h2>
                <p class="mt-1 text-sm text-emerald-900">Copy and share this link securely. It will not be shown again.</p>
                <div class="mt-3 flex flex-col gap-2 sm:flex-row">
                    <input class="min-w-0 flex-1 rounded-md border border-emerald-300 bg-white px-3 py-2 text-sm" readonly value={invitationUrl} aria-label="One-time invitation URL" />
                    <button type="button" onclick={copyInvitation} class="rounded-md bg-emerald-800 px-4 py-2 text-sm font-medium text-white hover:bg-emerald-900"> {copied ? 'Copied' : 'Copy link'} </button>
                </div>
            </section>
        {/if}

        {#if recoveryInvitationUrl}
            <section class="rounded-lg border border-amber-200 bg-amber-50 p-5" aria-labelledby="recovery-invitation-heading">
                <h2 id="recovery-invitation-heading" class="font-semibold text-amber-950">One-time recovery invitation URL</h2>
                <p class="mt-1 text-sm text-amber-900">Copy and share this link securely. It will not be shown again. The recipient will need to enroll a new credential.</p>
                <div class="mt-3 flex flex-col gap-2 sm:flex-row">
                    <input class="min-w-0 flex-1 rounded-md border border-amber-300 bg-white px-3 py-2 text-sm" readonly value={recoveryInvitationUrl} aria-label="One-time recovery invitation URL" />
                    <button type="button" onclick={copyRecoveryInvitation} class="rounded-md bg-amber-800 px-4 py-2 text-sm font-medium text-white hover:bg-amber-900">{recoveryCopied ? 'Copied' : 'Copy link'}</button>
                </div>
            </section>
        {/if}

        <section class="rounded-lg border border-slate-200 bg-white p-5 shadow-sm" aria-labelledby="create-heading">
            <h2 id="create-heading" class="text-lg font-semibold">Add a user</h2>
            <form class="mt-4 grid gap-4 md:grid-cols-2" onsubmit={(event) => { event.preventDefault(); createForm.post('/admin/users'); }}>
                <label class="text-sm font-medium">Name
                    <input bind:value={createForm.name} name="name" required autocomplete="name" class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 font-normal" />
                    {#if createForm.errors.name}<span class="mt-1 block text-sm text-red-700">{createForm.errors.name}</span>{/if}
                </label>
                <label class="text-sm font-medium">Email
                    <input bind:value={createForm.email} name="email" type="email" required autocomplete="email" class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 font-normal" />
                    {#if createForm.errors.email}<span class="mt-1 block text-sm text-red-700">{createForm.errors.email}</span>{/if}
                </label>
                <label class="flex items-center gap-2 text-sm md:col-span-2">
                    <input type="checkbox" bind:checked={createForm.administrator} name="administrator" class="rounded border-slate-300" />
                    Administrator access
                </label>
                <div class="md:col-span-2">
                    {#if formError(createForm.errors, 'general')}<p role="alert" class="mb-2 text-sm text-red-700">{formError(createForm.errors, 'general')}</p>{/if}
                    <button disabled={createForm.processing} class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white disabled:opacity-60">{createForm.processing ? 'Creating…' : 'Create user'}</button>
                </div>
            </form>
        </section>

        <section aria-labelledby="users-heading">
            <div class="mb-3 flex items-end justify-between">
                <h2 id="users-heading" class="text-lg font-semibold">All users</h2>
                <p class="text-sm text-slate-500">{users.length} {users.length === 1 ? 'account' : 'accounts'}</p>
            </div>
            {#if users.length === 0}
                <div class="rounded-lg border border-dashed border-slate-300 bg-white p-8 text-center text-sm text-slate-600">No users yet. Create an account above to get started.</div>
            {:else}
                <div class="overflow-x-auto rounded-lg border border-slate-200 bg-white shadow-sm">
                    <table class="w-full min-w-[900px] text-left text-sm">
                        <thead class="bg-slate-50 text-xs uppercase tracking-wide text-slate-600">
                            <tr><th class="px-4 py-3">Account</th><th class="px-4 py-3">Created</th><th class="px-4 py-3">Access</th><th class="px-4 py-3">Manage</th></tr>
                        </thead>
                        <tbody class="divide-y divide-slate-200">
                            {#each users as user (user.id)}
                                <UserRow {user} {currentUser} />
                            {/each}
                        </tbody>
                    </table>
                </div>
            {/if}
        </section>
    </div>
</AppLayout>
