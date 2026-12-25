package middleware

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
)

// Recovery logs handler panics and uses respond to send an error response.
// If the response has already started, it aborts the connection so that the client does not mistake
// a truncated body for a complete one. http.ErrAbortHandler is passed through unchanged.
func Recovery(logger *slog.Logger, respond http.HandlerFunc) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			recorder := &statusRecorder{ResponseWriter: w, statusCode: http.StatusOK}

			defer func() {
				recovered := recover()
				if recovered == nil {
					return
				}
				if recovered == http.ErrAbortHandler {
					panic(recovered)
				}

				logger.ErrorContext(
					r.Context(),
					"http handler panicked",
					slog.String("request_id", RequestIDFromContext(r.Context())),
					slog.String("panic", fmt.Sprint(recovered)),
					slog.String("stack", string(debug.Stack())),
				)
				if recorder.wroteHeader {
					panic(http.ErrAbortHandler)
				}
				respond(recorder, r)
			}()

			next.ServeHTTP(recorder, r)
		})
	}
}
