package middleware

import (
	"log/slog"
	"net/http"
	"slices"
	"time"
)

// Logging records structured HTTP request logs with status code, duration and request ID.
// Successful requests to probePaths are logged at debug level because probes are frequent.
func Logging(logger *slog.Logger, probePaths ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			recorder := &statusRecorder{ResponseWriter: w, statusCode: http.StatusOK}

			// Deferred so that aborted requests are logged too.
			defer func() {
				level := slog.LevelInfo
				if recorder.statusCode < http.StatusBadRequest && slices.Contains(probePaths, r.URL.Path) {
					level = slog.LevelDebug
				}
				logger.LogAttrs(
					r.Context(),
					level,
					"http request completed",
					slog.String("request_id", RequestIDFromContext(r.Context())),
					slog.String("method", r.Method),
					slog.String("path", r.URL.Path),
					slog.Int("status", recorder.statusCode),
					slog.Int64("duration_ms", time.Since(start).Milliseconds()),
				)
			}()

			next.ServeHTTP(recorder, r)
		})
	}
}

// statusRecorder tracks the final status code and whether a response has been started.
type statusRecorder struct {
	http.ResponseWriter
	statusCode  int
	wroteHeader bool
}

// WriteHeader records the first final status code and forwards the call.
func (s *statusRecorder) WriteHeader(code int) {
	// Informational responses, except protocol switches, precede the final status.
	isFinal := code >= http.StatusOK || code == http.StatusSwitchingProtocols
	if isFinal && !s.wroteHeader {
		s.statusCode = code
		s.wroteHeader = true
	}
	s.ResponseWriter.WriteHeader(code)
}

// Write marks the response as started and forwards the body.
func (s *statusRecorder) Write(body []byte) (int, error) {
	s.wroteHeader = true
	return s.ResponseWriter.Write(body)
}

// Unwrap lets http.ResponseController reach optional features of the underlying writer.
func (s *statusRecorder) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}
