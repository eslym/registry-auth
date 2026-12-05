# Local lifecycle patch

Based on github.com/devhammed/caddy-laravel v0.1.1 (MIT).
The dedicated `laravel` directive, options factory, console integration and
request dispatch are preserved. `SetAppLifecycle` adds one provisioning hook
returning an application-owned closer. Provisioning failure closes Laravel;
cleanup closes the lifecycle lease and Laravel exactly once.

This patch is necessary because v0.1.1 only closes Laravel's built-in resources.
It can be removed when the upstream module supplies an equivalent lifecycle seam.
