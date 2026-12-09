<script lang="ts">
    import { untrack } from 'svelte';
    import { Link, useForm } from '@inertiajs/svelte';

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
    type Props = { user: User; currentUser: CurrentUser };
    type EditData = { name: string; email: string; administrator: boolean; disabled: boolean };

    let { user, currentUser }: Props = $props();
    let editForm = useForm<EditData>({ name: '', email: '', administrator: false, disabled: false });
    let lastSyncedUser: User | undefined;
    $effect(() => {
        if (user === lastSyncedUser) return;

        const previous = lastSyncedUser;
        untrack(() => {
            if (!previous || editForm.name === previous.name) editForm.name = user.name;
            if (!previous || editForm.email === previous.email) editForm.email = user.email;
            if (!previous || editForm.administrator === previous.administrator) editForm.administrator = user.administrator;
            if (!previous || editForm.disabled === previous.disabled) editForm.disabled = user.disabled;
        });
        lastSyncedUser = user;
    });
    let invitationForm = useForm({});
    let recoveryInvitationForm = useForm({});
    let deletionForm = useForm({});

    function formError(errors: object, key: string): string | undefined {
        const message: unknown = (errors as Record<string, unknown>)[key];
        return typeof message === 'string' ? message : undefined;
    }

    function issueInvitation() {
        invitationForm.post(`/admin/users/${user.id}/invitations`);
    }

    function issueRecoveryInvitation() {
        recoveryInvitationForm.post(`/admin/users/${user.id}/recovery-invitations`);
    }

    function deleteUser() {
        if (confirm(`Delete ${user.name}? This action cannot be undone.`)) {
            deletionForm.delete(`/admin/users/${user.id}`);
        }
    }
</script>

<tr class="align-top">
    <td class="px-4 py-4">
        <form class="space-y-2" onsubmit={(event) => { event.preventDefault(); editForm.put(`/admin/users/${user.id}`); }}>
            <label class="sr-only" for={`name-${user.id}`}>Name</label>
            <input id={`name-${user.id}`} bind:value={editForm.name} name="name" required class="w-full rounded border border-slate-300 px-2 py-1.5 font-medium" />
            {#if editForm.errors.name}<p class="text-xs text-red-700">{editForm.errors.name}</p>{/if}
            <label class="sr-only" for={`email-${user.id}`}>Email</label>
            <input id={`email-${user.id}`} bind:value={editForm.email} name="email" type="email" required class="w-full rounded border border-slate-300 px-2 py-1.5 text-slate-600" />
            {#if editForm.errors.email}<p class="text-xs text-red-700">{editForm.errors.email}</p>{/if}
            <label class="flex items-center gap-2"><input type="checkbox" bind:checked={editForm.administrator} name="administrator" /> Administrator</label>
            {#if formError(editForm.errors, 'general')}<p role="alert" class="text-xs text-red-700">{formError(editForm.errors, 'general')}</p>{/if}
            <button disabled={editForm.processing} class="rounded border border-slate-300 px-3 py-1.5 text-xs font-medium hover:bg-slate-50 disabled:opacity-60">Save changes</button>
        </form>
    </td>
    <td class="whitespace-nowrap px-4 py-4 text-slate-600">{new Date(user.created_at).toLocaleDateString()}</td>
    <td class="px-4 py-4">
        <label class="flex items-center gap-2"><input type="checkbox" bind:checked={editForm.disabled} aria-label={`Disable ${user.name}`} /> Disabled</label>
        <span class="mt-2 inline-block rounded-full px-2 py-1 text-xs font-medium {user.disabled ? 'bg-red-100 text-red-800' : 'bg-emerald-100 text-emerald-800'}">{user.disabled ? 'Disabled' : 'Enabled'}</span>
    </td>
    <td class="space-y-2 px-4 py-4">
        <Link href={`/admin/users/${user.id}/rules`} class="block rounded border border-blue-300 px-3 py-1.5 text-xs font-medium text-blue-800 hover:bg-blue-50">Authorization rules</Link>
        {#if user.enrolled}
            <span class="block text-xs font-medium text-emerald-700">Enrolled</span>
            <button type="button" onclick={issueRecoveryInvitation} disabled={recoveryInvitationForm.processing} class="block rounded border border-amber-300 px-3 py-1.5 text-xs font-medium text-amber-800 hover:bg-amber-50 disabled:opacity-50">{recoveryInvitationForm.processing ? 'Issuing…' : 'Issue recovery invitation'}</button>
            {#if formError(recoveryInvitationForm.errors, 'general')}<p role="alert" class="text-xs text-red-700">{formError(recoveryInvitationForm.errors, 'general')}</p>{/if}
        {:else}
            <button type="button" onclick={issueInvitation} disabled={invitationForm.processing} class="block rounded border border-blue-300 px-3 py-1.5 text-xs font-medium text-blue-800 hover:bg-blue-50 disabled:opacity-50">Issue enrollment invitation</button>
            {#if formError(invitationForm.errors, 'general')}<p role="alert" class="text-xs text-red-700">{formError(invitationForm.errors, 'general')}</p>{/if}
        {/if}
        <button type="button" onclick={deleteUser} disabled={user.id === currentUser.id || deletionForm.processing} class="block rounded border border-red-300 px-3 py-1.5 text-xs font-medium text-red-800 hover:bg-red-50 disabled:cursor-not-allowed disabled:opacity-50">Delete user</button>
        {#if formError(deletionForm.errors, 'general')}<p role="alert" class="text-xs text-red-700">{formError(deletionForm.errors, 'general')}</p>{/if}
        {#if user.id === currentUser.id}<p class="text-xs text-slate-500">You cannot delete your own account here.</p>{/if}
    </td>
</tr>
