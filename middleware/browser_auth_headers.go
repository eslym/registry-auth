package middleware

import "go.laravel.com/web"

type BrowserAuthHeaders struct{}

func (BrowserAuthHeaders) Handle(r *web.Request, next web.Next) *web.Response {
	return next(r).
		WithHeader("Cache-Control", "no-store").
		WithHeader("Referrer-Policy", "no-referrer")
}
