package main

import (
	caddycmd "github.com/caddyserver/caddy/v2/cmd"
	_ "github.com/caddyserver/caddy/v2/modules/standard"

	"github.com/eslym/registry-auth/bootstrap"
)

func main() {
	bootstrap.ConfigureCaddy()
	caddycmd.Main()
}
