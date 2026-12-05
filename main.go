package main

import (
	"log"

	caddycmd "github.com/caddyserver/caddy/v2/cmd"
	_ "github.com/caddyserver/caddy/v2/modules/standard"
	caddylaravel "github.com/devhammed/caddy-laravel"
	laravel "go.laravel.com"

	"app/bootstrap"
	"app/registry"
)

func main() {
	caddylaravel.SetOptionsFactory(func() laravel.Options {
		return bootstrap.Options()
	})
	defer func() {
		if err := registry.Shutdown(); err != nil {
			log.Printf("shut down embedded registry: %v", err)
		}
	}()
	caddycmd.Main()
}
