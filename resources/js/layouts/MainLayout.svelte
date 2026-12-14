<script lang="ts">
	import favicon from '$images/favicon.svg';
	import type { PageProps } from '@inertiajs/core';
	import { Link, usePage } from '@inertiajs/svelte';
	import { Button, buttonVariants } from '$lib/components/ui/button';
	import * as Dialog from '$lib/components/ui/dialog';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu';
	import type { Snippet } from 'svelte';
	import { Separator } from '$lib/components/ui/separator';
	import ThemeSelect from '$lib/components/app/ThemeSelect.svelte';

	const page = usePage<
		PageProps & {
			auth: { user: { name: string; email: string; administrator: boolean } | null };
		}
	>();

	let { children, appName }: PageProps & { children: Snippet } = $props();

	let logoutDialog = $state(false);
</script>

<div class="mx-auto max-w-5xl px-4">
	<header class="flex flex-row items-center gap-4 py-2.5">
		<div class="mr-auto flex flex-row items-center gap-2 text-lg font-semibold">
			<img src={favicon} alt="Logo" class="size-10" />
			{appName}
		</div>
		<Link href="/repositories" class={buttonVariants({ variant: 'ghost' })}>Repositories</Link>
		{#if page.props.auth.user}
			<DropdownMenu.Root>
				<DropdownMenu.Trigger class={buttonVariants({ variant: 'ghost' })}>
					Profile
				</DropdownMenu.Trigger>
				<DropdownMenu.Content align="center">
					<DropdownMenu.Group>
						<DropdownMenu.Label>
							{page.props.auth.user.name}
						</DropdownMenu.Label>
						<DropdownMenu.Separator />
					</DropdownMenu.Group>
					<DropdownMenu.Group>
						<DropdownMenu.Item>
							{#snippet child({ props })}
								<Link href="/profile/tokens" {...props}>Tokens</Link>
							{/snippet}
						</DropdownMenu.Item>
						<DropdownMenu.Item>
							{#snippet child({ props })}
								<Link href="/profile/password" {...props}>Password</Link>
							{/snippet}
						</DropdownMenu.Item>
					</DropdownMenu.Group>
				</DropdownMenu.Content>
			</DropdownMenu.Root>
			{#if page.props.auth.user.administrator}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger class={buttonVariants({ variant: 'ghost' })}>
						Admin
					</DropdownMenu.Trigger>
					<DropdownMenu.Content align="center">
						<DropdownMenu.Group>
							<DropdownMenu.Item>
								{#snippet child({ props })}
									<Link href="/admin/users" {...props}>Users</Link>
								{/snippet}
							</DropdownMenu.Item>
							<DropdownMenu.Item>
								{#snippet child({ props })}
									<Link href="/admin/groups" {...props}>Groups</Link>
								{/snippet}
							</DropdownMenu.Item>
							<DropdownMenu.Item>
								{#snippet child({ props })}
									<Link href="/admin/anonymous-access" {...props}>Anonymous Access</Link>
								{/snippet}
							</DropdownMenu.Item>
							<DropdownMenu.Item>
								{#snippet child({ props })}
									<Link href="/admin/maintenance" {...props}>Maintenance</Link>
								{/snippet}
							</DropdownMenu.Item>
							<DropdownMenu.Item>
								{#snippet child({ props })}
									<Link href="/admin/audit" {...props}>Security Audit</Link>
								{/snippet}
							</DropdownMenu.Item>
						</DropdownMenu.Group>
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			{/if}
			<Button variant="ghost" onclick={() => (logoutDialog = true)}>Logout</Button>
		{:else}
			<Link href="/login" class={buttonVariants({ variant: 'ghost' })}>Sign In</Link>
		{/if}
		<ThemeSelect class={buttonVariants({ variant: 'ghost' })} />
	</header>
	<Separator />
	{@render children?.()}
</div>

<Dialog.Root bind:open={logoutDialog}>
	<Dialog.Content>
		<Dialog.Header>
			<Dialog.Title>Logout</Dialog.Title>
			<Dialog.Description>Are you sure you want to logout?</Dialog.Description>
		</Dialog.Header>
		<Dialog.Footer>
			<Dialog.Close class={buttonVariants({ variant: 'secondary' })}>Cancel</Dialog.Close>
			<Link href="/logout" method="post" as="button" class={buttonVariants()}>Logout</Link>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
