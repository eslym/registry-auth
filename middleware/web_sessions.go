package middleware

import (
	"crypto/sha256"
	"encoding/hex"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/services"
)

type WebSession struct{}

func (WebSession) Handle(r *web.Request, next web.Next) *web.Response {
	token, ok := r.Session().Value[string]("web_session")
	if ok {
		sum := sha256.Sum256([]byte(token))
		s := services.From(r)
		now := date.Now(r).Unix()
		result, err := db.Exec(r, `UPDATE web_sessions SET last_seen_at = ?
			WHERE verifier = ? AND created_at > ? AND last_seen_at > ?
			AND EXISTS (SELECT 1 FROM users WHERE users.id = web_sessions.user_id AND disabled = 0)`,
			now, hex.EncodeToString(sum[:]), now-int64(s.SessionAbsoluteLifetime.Seconds()), now-int64(s.SessionIdleLifetime.Seconds()))
		if err != nil {
			return web.Abort(503)
		}
		count, err := result.RowsAffected()
		if err != nil {
			return web.Abort(503)
		}
		if count != 1 {
			r.Session().Invalidate()
		}
	}
	return next(r).WithHeader("Cache-Control", "no-store").WithHeader("Referrer-Policy", "no-referrer")
}
