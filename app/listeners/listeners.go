package listeners

import (
	"slices"

	laravel "go.laravel.com"
)

var All = slices.Concat(
	[]laravel.Listener{laravel.Listen(HandleExample)},
	accountListeners,
	policyListeners,
	registryListeners,
)
