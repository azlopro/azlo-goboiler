// File: internal/middleware/middleware.go
package middleware

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"azlo-goboiler/internal/config"
	"azlo-goboiler/internal/models"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/time/rate"
)

// SessionChecker reports whether a token's session is still valid.
type SessionChecker interface {
	SessionValid(ctx context.Context, userID string, version int) (bool, error)
}

type Middleware struct {
	app      *config.Application
	sessions SessionChecker
}

func New(app *config.Application, sessions SessionChecker) *Middleware {
	return &Middleware{app: app, sessions: sessions}
}

// --- RESPONSE WRITER for logging ---
type responseWriter struct {
	http.ResponseWriter
	statusCode int
	size       int
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

func (rw *responseWriter) Write(b []byte) (int, error) {
	size, err := rw.ResponseWriter.Write(b)
	rw.size += size
	return size, err
}

// --- REQUEST ID MIDDLEWARE ---

// Client-supplied IDs end up in logs and JSON, so only a safe format is accepted.
var validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

func (mw *Middleware) RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := r.Header.Get("X-Request-ID")
		if !validRequestID.MatchString(requestID) {
			requestID = uuid.New().String()
		}

		ctx := context.WithValue(r.Context(), config.RequestIDKey, requestID)

		w.Header().Set("X-Request-ID", requestID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// --- ENHANCED LOGGING MIDDLEWARE ---
func (mw *Middleware) Logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		requestID := getRequestID(r.Context())

		wrapped := &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}
		next.ServeHTTP(wrapped, r)

		duration := time.Since(start)

		// Get Trace ID from OTel span
		span := trace.SpanFromContext(r.Context())
		traceID := span.SpanContext().TraceID().String()

		// Log request with detailed information
		logEvent := mw.app.Logger.Info()

		// Add error level for 4xx and 5xx responses
		if wrapped.statusCode >= 400 {
			if wrapped.statusCode >= 500 {
				logEvent = mw.app.Logger.Error()
			} else {
				logEvent = mw.app.Logger.Warn()
			}
		}

		logEvent.
			Str("request_id", requestID).
			Str("trace_id", traceID).
			Str("method", r.Method).
			Str("path", r.URL.Path).
			Str("query", r.URL.RawQuery).
			Int("status", wrapped.statusCode).
			Dur("duration", duration).
			Str("ip", getClientIP(r)).
			Str("user_agent", r.UserAgent()).
			Int64("content_length", r.ContentLength).
			Int("response_size", wrapped.size).
			Msg("HTTP request processed")
	})
}

// --- ENHANCED RECOVERY MIDDLEWARE ---
func (mw *Middleware) Recovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				requestID := getRequestID(r.Context())

				mw.app.Logger.Error().
					Str("request_id", requestID).
					Str("panic", fmt.Sprintf("%v", err)).
					Bytes("stack", debug.Stack()).
					Str("path", r.URL.Path).
					Str("method", r.Method).
					Msg("Panic recovered")

				// Return a generic error response
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusInternalServerError)
				w.Write([]byte(`{"success":false,"error":"Internal server error","request_id":"` + requestID + `"}`))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// --- ENHANCED JWT MIDDLEWARE ---
func (mw *Middleware) JWT(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := getRequestID(r.Context())

		// Read the token from the secure cookie
		cookie, err := r.Cookie("jwt_token")
		if err != nil {
			mw.app.Logger.Warn().
				Str("request_id", requestID).
				Msg("Missing auth cookie")
			writeJSONError(w, http.StatusUnauthorized, "Auth cookie required", requestID)
			return
		}

		tokenString := cookie.Value
		claims := &models.SessionClaims{}

		token, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (interface{}, error) {
			if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
			}
			return []byte(mw.app.Config.App_Secret), nil
		},
			jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
			jwt.WithIssuer(config.JWTIssuer),
			jwt.WithExpirationRequired(),
		)

		if err != nil {
			status := http.StatusUnauthorized
			msg := "Invalid token"

			if errors.Is(err, jwt.ErrTokenExpired) {
				msg = "Token has expired"
				mw.app.Logger.Warn().
					Str("request_id", requestID).
					Str("user_id", claims.Subject).
					Msg("Expired token used")
			} else {
				mw.app.Logger.Warn().
					Str("request_id", requestID).
					Err(err).
					Msg("Token validation failed")
			}

			writeJSONError(w, status, msg, requestID)
			return
		}

		if !token.Valid {
			mw.app.Logger.Warn().
				Str("request_id", requestID).
				Msg("Invalid token used")
			writeJSONError(w, http.StatusUnauthorized, "Invalid token", requestID)
			return
		}

		// The signature is good, but the session may have been revoked
		valid, err := mw.sessions.SessionValid(r.Context(), claims.Subject, claims.SessionVersion)
		if err != nil {
			mw.app.Logger.Error().Str("request_id", requestID).Err(err).Msg("Session check failed")
			writeJSONError(w, http.StatusServiceUnavailable, "Service temporarily unavailable", requestID)
			return
		}
		if !valid {
			writeJSONError(w, http.StatusUnauthorized, "Session is no longer valid", requestID)
			return
		}

		// Add user ID and request ID to context
		ctx := context.WithValue(r.Context(), config.UserIDKey, claims.Subject)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// --- REDIS-BASED RATE LIMITER ---

// AllowRedis counts one hit against key and reports whether it is within limit
// for the current one-minute window. It fails open if Redis is unavailable.
func AllowRedis(ctx context.Context, app *config.Application, key string, limit int) bool {
	window := time.Now().Unix() / 60
	redisKey := fmt.Sprintf("ratelimit:%s:%d", key, window)

	pipe := app.Redis.TxPipeline()
	count := pipe.Incr(ctx, redisKey)
	pipe.Expire(ctx, redisKey, 2*time.Minute)

	if _, err := pipe.Exec(ctx); err != nil {
		app.Logger.Warn().Err(err).Msg("Redis rate limiter failed, allowing request")
		return true
	}
	return count.Val() <= int64(limit)
}

// --- FALLBACK IN-MEMORY RATE LIMITER ---
type visitor struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

type MemoryRateLimiter struct {
	visitors map[string]*visitor
	mu       sync.RWMutex
	rate     rate.Limit
	burst    int
}

func NewMemoryRateLimiter(rps int, burst int) *MemoryRateLimiter {
	rl := &MemoryRateLimiter{
		visitors: make(map[string]*visitor),
		rate:     rate.Limit(rps),
		burst:    burst,
	}
	go rl.cleanupVisitors()
	return rl
}

func (rl *MemoryRateLimiter) getLimiter(ip string) *rate.Limiter {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	v, exists := rl.visitors[ip]
	if !exists {
		limiter := rate.NewLimiter(rl.rate, rl.burst)
		rl.visitors[ip] = &visitor{limiter, time.Now()}
		return limiter
	}

	v.lastSeen = time.Now()
	return v.limiter
}

func (rl *MemoryRateLimiter) cleanupVisitors() {
	for {
		time.Sleep(time.Minute)
		rl.mu.Lock()
		for ip, v := range rl.visitors {
			if time.Since(v.lastSeen) > 15*time.Minute {
				delete(rl.visitors, ip)
			}
		}
		rl.mu.Unlock()
	}
}

func (mw *Middleware) RateLimit(next http.Handler) http.Handler {
	// Try Redis-based rate limiting first, fallback to memory-based
	var memoryLimiter *MemoryRateLimiter

	if mw.app.Redis == nil {
		memoryLimiter = NewMemoryRateLimiter(mw.app.Config.RateLimit, mw.app.Config.RateLimit*2)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := getRequestID(r.Context())
		ip := getClientIP(r)

		var allowed bool
		if memoryLimiter == nil {
			allowed = AllowRedis(r.Context(), mw.app, "ip:"+ip, mw.app.Config.RateLimit)
		} else {
			allowed = memoryLimiter.getLimiter(ip).Allow()
		}

		if !allowed {
			mw.app.Logger.Warn().
				Str("request_id", requestID).
				Str("ip", ip).
				Msg("Rate limit exceeded")
			writeJSONError(w, http.StatusTooManyRequests, "Rate limit exceeded", requestID)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// --- ENHANCED SECURITY MIDDLEWARE ---
func Security(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Standard Security Headers (Apply to everything)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-XSS-Protection", "1; mode=block")
		w.Header().Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains; preload")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		w.Header().Set("Server", "")

		// --- DYNAMIC CONTENT SECURITY POLICY ---
		// Default Strict Policy (For API and App) - Blocks inline scripts
		csp := "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com https://cdn.jsdelivr.net; font-src 'self' https://fonts.gstatic.com https://cdn.jsdelivr.net; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'"

		// Relaxed Policy (ONLY for Swagger UI) - Allows inline scripts
		if strings.HasPrefix(r.URL.Path, "/swagger/") {
			csp = "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com https://cdn.jsdelivr.net; font-src 'self' https://fonts.gstatic.com https://cdn.jsdelivr.net; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'"
		}

		w.Header().Set("Content-Security-Policy", csp)

		next.ServeHTTP(w, r)
	})
}

// --- TIMEOUT MIDDLEWARE ---

// Timeout aborts slow requests with a 503. http.TimeoutHandler buffers the
// response, so a late handler cannot write to it, and it re-raises handler
// panics on the request goroutine, where Recovery can catch them.
func (mw *Middleware) Timeout(timeout time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.TimeoutHandler(next, timeout, `{"success":false,"error":"Request timeout"}`)
	}
}

// --- BODY SIZE LIMIT MIDDLEWARE ---

// MaxBody rejects request bodies larger than limit bytes.
func MaxBody(limit int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			next.ServeHTTP(w, r)
		})
	}
}

// --- HELPER FUNCTIONS ---

func getRequestID(ctx context.Context) string {
	if requestID, ok := ctx.Value(config.RequestIDKey).(string); ok {
		return requestID
	}
	return "unknown"
}

// getClientIP returns the client address. nginx overwrites X-Real-IP with the
// connecting address. X-Forwarded-For is ignored because its first entry is
// supplied by the client and would allow rate limits to be bypassed.
func getClientIP(r *http.Request) string {
	if ip := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP"))); ip != nil {
		return ip.String()
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

func writeJSONError(w http.ResponseWriter, status int, message, requestID string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	response := fmt.Sprintf(`{"success":false,"error":"%s","request_id":"%s"}`, message, requestID)
	w.Write([]byte(response))
}
