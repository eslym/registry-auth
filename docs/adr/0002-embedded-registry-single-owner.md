# Embed Distribution inside Laravel with one registry owner

Accepted design, recorded 2026-12-10. Embed Distribution through its exported
HTTP application and mount it inside Laravel instead of starting a separate
registry process/listener or adding a separate Caddy registry route. This
keeps the `laravel` Caddy directive as the application entry point while
isolating registry traffic from browser sessions, CSRF, and UI fallbacks.

Use one application process per storage namespace. Overlapping Caddy
generations lease the same registry owner and share writer admission,
reconciliation, and maintenance coordination. SQLite on local persistent
storage provides application persistence without Redis. This deliberately
favors a small single-instance deployment over distributed coordination:
S3 storage does not enable shared-storage replicas, and pull-through caching
is outside the supported model.

Registry configuration changes require a controlled process restart while an
owner is active. Cleanup coordinates application-owned work and uses supported
upstream shutdown APIs without claiming a general dependency goroutine join
or bounded shutdown duration. See [lifecycle limits](../operations/registry-lifecycle.md)
and the [local Caddy lifecycle patch](../../third_party/caddy-laravel/README.md).
