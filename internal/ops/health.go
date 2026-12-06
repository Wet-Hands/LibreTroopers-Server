// Package ops holds operational endpoints that aren't part of the game
// protocol: /healthz now, and the optional Prometheus /metrics endpoint
// later (connected players, lobbies, tick duration, reports accepted
// and rejected).
package ops

import (
	"context"
	"net/http"
	"time"
)

// Pinger is anything whose health can be checked, such as the store.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Healthz answers 200 when the database is reachable and 503 otherwise.
func Healthz(db Pinger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if err := db.Ping(ctx); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("database unavailable\n"))
			return
		}
		_, _ = w.Write([]byte("ok\n"))
	})
}
