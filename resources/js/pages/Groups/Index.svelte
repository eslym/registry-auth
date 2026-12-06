<script lang="ts">
    import { useForm } from '@inertiajs/svelte';
    import AppLayout from '../../layouts/AppLayout.svelte';

    type Rule = { expression: string; actions: string[] };
    type Group = { id: number; name: string; rules: Rule[] };
    type User = { id: number; name: string; email: string; group_ids: number[] };
    type Props = { groups: Group[]; users: User[] };
    type Preview = { matched: boolean; actions: string[]; index: number };

    let { groups, users }: Props = $props();
    let createForm = useForm({ name: '' });
    let nameForm = useForm({ name: '' });
    let ruleForm = useForm({ rules: [] as Rule[] });
    let membershipForm = useForm({ group_ids: [] as number[] });
    let deleteForm = useForm({});
    let activeGroupId = $state<number | null>(null);
    let nameDrafts = $state<Record<number, string>>({});
    let ruleDrafts = $state<Record<number, Rule[]>>({});
    let membershipDrafts = $state<Record<number, number[]>>({});
    let membershipChoices = $state<Record<number, string>>({});
    let resourceType = $state('repository');
    let resourceName = $state('library/example');
    let previewUserId = $state<number | null>(null);
    let preview = $state<Preview | null>(null);
    let previewError = $state('');
    let previewing = $state(false);
    let previewRequestId = 0;

    function invalidatePreview() {
        previewRequestId += 1;
        preview = null;
        previewError = '';
        previewing = false;
    }

    function rulesFor(group: Group): Rule[] {
        return ruleDrafts[group.id] ?? group.rules;
    }

    function nameFor(group: Group): string {
        return nameDrafts[group.id] ?? group.name;
    }

    function membershipsFor(user: User): number[] {
        return membershipDrafts[user.id] ?? user.group_ids;
    }

    function openGroup(group: Group) {
        if (activeGroupId === group.id) {
            activeGroupId = null;
            invalidatePreview();
            return;
        }
        if (!(group.id in ruleDrafts)) {
            ruleDrafts[group.id] = group.rules.map((rule) => ({ expression: rule.expression, actions: [...rule.actions] }));
        }
        if (!(group.id in nameDrafts)) nameDrafts[group.id] = group.name;
        activeGroupId = group.id;
        invalidatePreview();
        nameForm.clearErrors();
        ruleForm.clearErrors();
    }

    function editableRules(group: Group): Rule[] {
        if (!(group.id in ruleDrafts)) {
            ruleDrafts[group.id] = group.rules.map((rule) => ({ expression: rule.expression, actions: [...rule.actions] }));
        }
        return ruleDrafts[group.id];
    }

    function editableMemberships(user: User): number[] {
        if (!(user.id in membershipDrafts)) membershipDrafts[user.id] = [...user.group_ids];
        return membershipDrafts[user.id];
    }

    function saveName(group: Group) {
        nameForm.name = nameFor(group);
        nameForm.put(`/groups/${group.id}`, {
            onSuccess: () => {
                delete nameDrafts[group.id];
                invalidatePreview();
            }
        });
    }

    function saveRules(group: Group) {
        ruleForm.rules = editableRules(group).map((rule) => ({ expression: rule.expression, actions: [...rule.actions] }));
        ruleForm.put(`/groups/${group.id}/authorization-rules`, {
            onSuccess: () => {
                delete ruleDrafts[group.id];
                invalidatePreview();
            }
        });
    }

    function saveMemberships(user: User) {
        membershipForm.group_ids = [...editableMemberships(user)];
        membershipForm.clearErrors();
        membershipForm.put(`/users/${user.id}/groups`, {
            onSuccess: () => {
                delete membershipDrafts[user.id];
                invalidatePreview();
            }
        });
    }

    function moveRule(group: Group, index: number, offset: number) {
        const rules = editableRules(group);
        const next = index + offset;
        if (next >= 0 && next < rules.length) {
            [rules[index], rules[next]] = [rules[next], rules[index]];
            invalidatePreview();
        }
    }

    function addMembership(user: User) {
        const id = Number(membershipChoices[user.id]);
        const selected = editableMemberships(user);
        if (Number.isInteger(id) && id > 0 && !selected.includes(id)) selected.push(id);
        invalidatePreview();
        membershipChoices[user.id] = '';
    }

    function moveMembership(user: User, index: number, offset: number) {
        const selected = editableMemberships(user);
        const next = index + offset;
        if (next >= 0 && next < selected.length) {
            [selected[index], selected[next]] = [selected[next], selected[index]];
            invalidatePreview();
        }
    }

    function removeMembership(user: User, index: number) {
        editableMemberships(user).splice(index, 1);
        invalidatePreview();
    }

    async function runPreview(group: Group) {
        const userId = previewUserId ?? users[0]?.id;
        if (userId === undefined) return;
        invalidatePreview();
        const requestId = previewRequestId;
        const rules = editableRules(group).map((rule) => ({ expression: rule.expression, actions: [...rule.actions] }));
        previewing = true;
        try {
            const response = await fetch(`/groups/${group.id}/authorization-rules/preview`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', Accept: 'application/json', 'X-Requested-With': 'XMLHttpRequest' },
                body: JSON.stringify({
                    user_id: userId,
                    rules,
                    resource_type: resourceType,
                    resource_name: resourceName,
                    credential_kind: 'pat'
                })
            });
            const result: unknown = await response.json();
            if (!response.ok) throw new Error('Check the rule expressions and try again.');
            if (requestId === previewRequestId) preview = result as Preview;
        } catch (error) {
            if (requestId === previewRequestId) previewError = error instanceof Error ? error.message : 'Preview is unavailable.';
        } finally {
            if (requestId === previewRequestId) previewing = false;
        }
    }
</script>

<svelte:head><title>Groups | Registry</title></svelte:head>

<AppLayout>
    <div class="space-y-8">
        <header>
            <p class="text-sm font-medium text-blue-700">Administration</p>
            <h1 class="mt-1 text-3xl font-semibold tracking-tight">Groups</h1>
            <p class="mt-2 max-w-3xl text-sm text-slate-600">Manage shared authorization rules. Accounts are checked first, then their groups in the order shown below. The first matching rule supplies the grant; grants are never combined.</p>
        </header>

        <section class="rounded-lg border border-slate-200 bg-white p-5 shadow-sm" aria-labelledby="create-heading">
            <h2 id="create-heading" class="text-lg font-semibold">Add a group</h2>
            <form class="mt-4 flex flex-col gap-3 sm:flex-row sm:items-end" onsubmit={(event) => { event.preventDefault(); createForm.post('/groups', { onSuccess: invalidatePreview }); }}>
                <label class="flex-1 text-sm font-medium">Group name
                    <input bind:value={createForm.name} name="name" required minlength="2" maxlength="255" class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 font-normal" />
                    {#if createForm.errors.name}<span role="alert" class="mt-1 block text-sm text-red-700">{createForm.errors.name}</span>{/if}
                </label>
                <button disabled={createForm.processing} class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white disabled:opacity-60">{createForm.processing ? 'Creating…' : 'Create group'}</button>
            </form>
        </section>

        <section aria-labelledby="groups-heading" class="space-y-4">
            <div class="flex items-end justify-between gap-4">
                <div><h2 id="groups-heading" class="text-lg font-semibold">All groups</h2><p class="text-sm text-slate-600">Edit group details, ordered rules, and test a draft rule against an account.</p></div>
                <p class="text-sm text-slate-500">{groups.length} {groups.length === 1 ? 'group' : 'groups'}</p>
            </div>
            {#each groups as group (group.id)}
                {@const editing = activeGroupId === group.id}
                {@const draftRules = rulesFor(group)}
                {@const draftName = nameFor(group)}
                <article class="overflow-hidden rounded-lg border border-slate-200 bg-white shadow-sm">
                    <div class="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 p-4">
                        <button type="button" aria-expanded={editing} onclick={() => openGroup(group)} class="text-left">
                            <span class="font-semibold">{group.name}</span>
                            <span class="ml-2 text-sm text-slate-500">{group.rules.length} {group.rules.length === 1 ? 'saved rule' : 'saved rules'}</span>
                        </button>
                        <button type="button" onclick={() => { if (confirm(`Delete the group “${group.name}”?`)) deleteForm.delete(`/groups/${group.id}`, { onSuccess: () => { delete nameDrafts[group.id]; delete ruleDrafts[group.id]; membershipDrafts = {}; if (activeGroupId === group.id) activeGroupId = null; invalidatePreview(); } }); }} class="rounded-md border border-red-200 px-3 py-1.5 text-sm font-medium text-red-700 hover:bg-red-50">Delete group</button>
                    </div>
                    {#if editing}
                        <div class="space-y-7 p-5">
                            <form class="flex flex-col gap-3 sm:flex-row sm:items-end" onsubmit={(event) => { event.preventDefault(); saveName(group); }}>
                                <label class="flex-1 text-sm font-medium">Group name
                                    <input value={draftName} oninput={(event) => { nameDrafts[group.id] = event.currentTarget.value; invalidatePreview(); }} required minlength="2" maxlength="255" class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 font-normal" />
                                    {#if nameForm.errors.name}<span role="alert" class="mt-1 block text-sm text-red-700">{nameForm.errors.name}</span>{/if}
                                </label>
                                <button disabled={nameForm.processing} class="rounded-md border border-slate-300 px-4 py-2 text-sm font-medium disabled:opacity-60">{nameForm.processing ? 'Saving…' : 'Save name'}</button>
                            </form>

                            <section class="space-y-4" aria-label={`Authorization rules for ${group.name}`}>
                                <div class="flex items-end justify-between gap-4"><div><h3 class="font-semibold">Ordered rules</h3><p class="text-sm text-slate-600">The first matching rule supplies the grant. An empty action list denies access.</p></div><button type="button" onclick={() => { editableRules(group).push({ expression: '', actions: [] }); invalidatePreview(); }} class="rounded-md border border-slate-300 px-3 py-2 text-sm font-medium">Add rule</button></div>
                                {#each draftRules as rule, index (rule)}
                                    <div class="rounded-lg border border-slate-200 p-4">
                                        <div class="mb-3 flex items-center justify-between gap-3"><h4 class="font-medium">Priority {index + 1}</h4><div class="flex gap-2"><button type="button" aria-label={`Move rule ${index + 1} up`} disabled={index === 0} onclick={() => moveRule(group, index, -1)} class="rounded border px-3 py-1 disabled:opacity-40">↑</button><button type="button" aria-label={`Move rule ${index + 1} down`} disabled={index === draftRules.length - 1} onclick={() => moveRule(group, index, 1)} class="rounded border px-3 py-1 disabled:opacity-40">↓</button><button type="button" aria-label={`Remove rule ${index + 1}`} onclick={() => { editableRules(group).splice(index, 1); invalidatePreview(); }} class="rounded border border-red-200 px-3 py-1 text-sm text-red-700">Remove</button></div></div>
                                        <label class="block text-sm font-medium">CEL expression<textarea bind:value={rule.expression} oninput={invalidatePreview} maxlength="4096" rows="3" class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 font-mono text-sm font-normal" placeholder='resource_type == "repository" &amp;&amp; glob("library/**", resource_name)'></textarea></label>
                                        <label class="mt-4 block text-sm font-medium">Actions <span class="font-normal text-slate-500">(one per line; leave empty to deny)</span><textarea value={rule.actions.join('\n')} oninput={(event) => { rule.actions = event.currentTarget.value.split('\n').map((action) => action.trim()).filter(Boolean); invalidatePreview(); }} rows="2" class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 font-mono text-sm font-normal" placeholder="pull&#10;push"></textarea></label>
                                    </div>
                                {:else}
                                    <div class="rounded-lg border border-dashed border-slate-300 p-6 text-center text-sm text-slate-600">No rules. This group grants no access unless a rule is added.</div>
                                {/each}
                                {#if ruleForm.errors.rules}<p role="alert" class="text-sm text-red-700">{ruleForm.errors.rules}</p>{/if}
                                <button type="button" onclick={() => saveRules(group)} disabled={ruleForm.processing} class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white disabled:opacity-60">{ruleForm.processing ? 'Saving…' : 'Save rules'}</button>
                            </section>

                            <section class="rounded-lg border border-slate-200 bg-slate-50 p-5" aria-labelledby={`preview-${group.id}`}>
                                <h3 id={`preview-${group.id}`} class="font-semibold">Draft rule preview</h3>
                                <p class="mt-1 text-sm text-slate-600">Test this group’s draft rule with an account and resource. This shows account/group policy evaluation only—not PAT restrictions or a promise that a token can perform the action.</p>
                                <div class="mt-4 grid gap-4 md:grid-cols-3">
                                    <label class="text-sm font-medium">Account<select value={previewUserId ?? users[0]?.id ?? ''} onchange={(event) => { previewUserId = Number(event.currentTarget.value); invalidatePreview(); }} class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2">{#each users as user (user.id)}<option value={user.id}>{user.name} ({user.email})</option>{/each}</select></label>
                                    <label class="text-sm font-medium">Resource type<input bind:value={resourceType} oninput={invalidatePreview} class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2" /></label>
                                    <label class="text-sm font-medium">Resource name<input bind:value={resourceName} oninput={invalidatePreview} class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2" /></label>
                                </div>
                                <button type="button" onclick={() => runPreview(group)} disabled={previewing || users.length === 0} class="mt-4 rounded-md border border-slate-300 bg-white px-4 py-2 text-sm font-medium disabled:opacity-60">{previewing ? 'Checking…' : 'Run preview'}</button>
                                {#if previewError}<p role="alert" class="mt-3 text-sm text-red-700">{previewError}</p>{/if}
                                {#if preview}<div role="status" class={`mt-4 rounded-md border p-4 text-sm ${preview.matched && preview.actions.length ? 'border-emerald-200 bg-emerald-50 text-emerald-950' : 'border-amber-200 bg-amber-50 text-amber-950'}`}><strong>{preview.matched ? `First match: rule ${preview.index + 1}` : 'No match — denied'}</strong><p class="mt-1">Actions: {preview.actions.length ? preview.actions.join(', ') : 'none (deny)'}</p><p class="mt-1 text-xs">The preview uses saved account memberships; draft membership edits are not included.</p></div>{/if}
                            </section>
                        </div>
                    {/if}
                </article>
            {:else}
                <div class="rounded-lg border border-dashed border-slate-300 bg-white p-8 text-center text-sm text-slate-600">No groups yet. Create a group above to define shared authorization rules.</div>
            {/each}
        </section>

        <section class="space-y-4" aria-labelledby="members-heading">
            <div><h2 id="members-heading" class="text-lg font-semibold">Account memberships</h2><p class="mt-1 text-sm text-slate-600">Membership order controls group precedence. Save changes before using the account preview.</p></div>
            {#each users as user (user.id)}
                {@const selectedGroups = membershipsFor(user)}
                <article class="rounded-lg border border-slate-200 bg-white p-5 shadow-sm">
                    <div class="flex flex-wrap items-baseline justify-between gap-2"><h3 class="font-semibold">{user.name}</h3><p class="text-sm text-slate-500">{user.email}</p></div>
                    {#if selectedGroups.length}
                        <ol class="mt-4 space-y-2" aria-label={`Group precedence for ${user.name}`}>
                            {#each selectedGroups as groupId, index (groupId)}
                                {@const group = groups.find((item) => item.id === groupId)}
                                {#if group}
                                    <li class="flex items-center justify-between gap-3 rounded-md border border-slate-200 px-3 py-2">
                                        <span class="text-sm"><span class="mr-2 text-slate-500">{index + 1}.</span>{group.name}</span>
                                        <span class="flex gap-2"><button type="button" aria-label={`Move ${group.name} membership up for ${user.name}`} disabled={index === 0} onclick={() => moveMembership(user, index, -1)} class="rounded border px-2 py-1 disabled:opacity-40">↑</button><button type="button" aria-label={`Move ${group.name} membership down for ${user.name}`} disabled={index === selectedGroups.length - 1} onclick={() => moveMembership(user, index, 1)} class="rounded border px-2 py-1 disabled:opacity-40">↓</button><button type="button" aria-label={`Remove ${group.name} from ${user.name}`} onclick={() => removeMembership(user, index)} class="rounded border border-red-200 px-2 py-1 text-sm text-red-700">Remove</button></span>
                                    </li>
                                {/if}
                            {/each}
                        </ol>
                    {:else}
                        <p class="mt-3 text-sm text-slate-600">No group memberships.</p>
                    {/if}
                    <div class="mt-4 flex flex-wrap items-end gap-3">
                        <label class="min-w-56 flex-1 text-sm font-medium">Add group
                            <select bind:value={membershipChoices[user.id]} class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2"><option value="">Choose a group</option>{#each groups.filter((group) => !selectedGroups.includes(group.id)) as group (group.id)}<option value={group.id}>{group.name}</option>{/each}</select>
                        </label>
                        <button type="button" onclick={() => addMembership(user)} disabled={!membershipChoices[user.id]} class="rounded-md border border-slate-300 px-4 py-2 text-sm font-medium disabled:opacity-50">Add membership</button>
                        <button type="button" onclick={() => saveMemberships(user)} disabled={membershipForm.processing} class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white disabled:opacity-60">{membershipForm.processing ? 'Saving…' : 'Save order'}</button>
                    </div>
                    {#if membershipForm.errors.group_ids}<p role="alert" class="mt-2 text-sm text-red-700">{membershipForm.errors.group_ids}</p>{/if}
                </article>
            {:else}
                <div class="rounded-lg border border-dashed border-slate-300 bg-white p-8 text-center text-sm text-slate-600">No accounts available to assign.</div>
            {/each}
        </section>
    </div>
</AppLayout>
