package listeners

import (
	"slices"
)

var All = slices.Concat(
	accountListeners,
	policyListeners,
	registryListeners,
)
