# Local lifecycle and proxy integration

Based on github.com/devhammed/caddy-laravel v0.1.1 (MIT).
The dedicated `laravel` directive, options factory, console integration and
request dispatch are preserved. `SetAppLifecycle` adds one provisioning hook
returning an application-owned closer. Provisioning failure closes Laravel;
cleanup closes the lifecycle lease and Laravel exactly once. The `laravel serve`
command uses the same hook before starting Laravel's HTTP server and releases
the lease after the server drains. Workers and one-off commands skip the hook.

This patch is necessary because v0.1.1 only closes Laravel's built-in resources.
The embedded handler also passes [Caddy's proxy decision](../docs/research/caddy-trusted-proxies.md)
to Laravel. Only the Caddy-provisioned application trusts the adapter's synthetic
loopback peer. The adapter removes incoming forwarding claims before supplying
the resolved IP and trusted scheme and host. Replacing this patch requires
equivalent lifecycle and request handling.
