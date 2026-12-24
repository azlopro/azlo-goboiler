// File: internal/middleware/middleware.go
package middleware

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"runtime/debug"
	"slices"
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

// SessionChecker looks up what a logged-in user may do right now.
type SessionChecker interface {
	SessionValid(ctx context.Context, userID string, version int) (bool, error)
	Role(ctx context.Context, userID string) (string, error)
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

		// Never the query (what comes after ? in the address), as it holds what
		// people search for, such as names and emails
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
			Int("status", wrapped.statusCode).
			Dur("duration", duration).
			Str("ip", getClientIP(r)).
			Str("user_agent", r.UserAgent()).
			Int64("content_length", r.ContentLength).
			Int("response_size", wrapped.size).
			Msg("HTTP request processed")
	})
}

type queryKey struct{}

// WithoutQuery hides what comes after ? in the address from a middleware, but not
// from what comes after it. Tracing would otherwise store what people search for.
func WithoutQuery(mw func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	withQuery := func(r *http.Request, query string) *http.Request {
		u := *r.URL
		u.RawQuery = query
		r = r.WithContext(context.WithValue(r.Context(), queryKey{}, r.URL.RawQuery))
		r.URL = &u
		return r
	}
	return func(next http.Handler) http.Handler {
		hidden := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			query, _ := r.Context().Value(queryKey{}).(string)
			next.ServeHTTP(w, withQuery(r, query))
		}))
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hidden.ServeHTTP(w, withQuery(r, ""))
		})
	}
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

// --- TOKENS ---

// ParseToken verifies a login token's signature, algorithm, issuer and expiry.
// The claims are returned even on error, for logging only.
func ParseToken(app *config.Application, token string) (*models.SessionClaims, error) {
	claims := &models.SessionClaims{}
	_, err := jwt.ParseWithClaims(token, claims,
		func(*jwt.Token) (any, error) { return []byte(app.Config.App_Secret), nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(config.JWTIssuer),
		jwt.WithExpirationRequired(),
	)
	return claims, err
}

// revokedKey stores a hash, so Redis never holds a usable token.
func revokedKey(token string) string {
	return fmt.Sprintf("revoked:%x", sha256.Sum256([]byte(token)))
}

// RevokeToken blocks a token until it would have expired. Invalid tokens are
// ignored, as they are already useless.
func RevokeToken(ctx context.Context, app *config.Application, token string) error {
	claims, err := ParseToken(app, token)
	if err != nil {
		return nil
	}
	// The extra second keeps the entry until the token has really expired
	ttl := time.Until(claims.ExpiresAt.Time) + time.Second
	return app.Redis.Set(ctx, revokedKey(token), 1, ttl).Err()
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

		claims, err := ParseToken(mw.app, tokenString)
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

		// The signature is good, but the session may have been revoked
		valid, err := mw.sessions.SessionValid(r.Context(), claims.Subject, claims.SessionVersion)
		if err == nil && valid {
			var revoked int64
			revoked, err = mw.app.Redis.Exists(r.Context(), revokedKey(tokenString)).Result()
			valid = revoked == 0
		}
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

// RequireRole lets only users with one of the given roles through. Use it after
// JWT. The role is read from the database each time, so changes work at once.
func (mw *Middleware) RequireRole(roles ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requestID := getRequestID(r.Context())
			userID, _ := r.Context().Value(config.UserIDKey).(string)
			role, err := mw.sessions.Role(r.Context(), userID)
			if err != nil {
				mw.app.Logger.Error().Str("request_id", requestID).Err(err).Msg("Role check failed")
				writeJSONError(w, http.StatusServiceUnavailable, "Service temporarily unavailable", requestID)
				return
			}
			if !slices.Contains(roles, role) {
				mw.app.Logger.Warn().Str("request_id", requestID).Str("user_id", userID).
					Str("path", r.URL.Path).Msg("User lacks the role for this route")
				writeJSONError(w, http.StatusForbidden, "You do not have access to this", requestID)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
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
			allowed = AllowRedis(r.Context(), mw.app, "ip:"+ClientNetwork(r), mw.app.Config.RateLimit)
		} else {
			allowed = memoryLimiter.getLimiter(ClientNetwork(r)).Allow()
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
		w.Header().Set("Cache-Control", "no-store") // Responses can hold personal data
		w.Header().Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains; preload")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		w.Header().Set("Server", "")

		// --- DYNAMIC CONTENT SECURITY POLICY ---
		// The API only returns data, so nothing may load. nginx sets the policy for pages.
		csp := "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'"

		// Relaxed Policy (ONLY for Swagger UI) - Allows inline scripts
		if strings.HasPrefix(r.URL.Path, "/swagger/") {
			csp = "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'"
		}

		w.Header().Set("Content-Security-Policy", csp)

		next.ServeHTTP(w, r)
	})
}

// SameOrigin refuses changes requested by pages on other websites. The session
// cookie is not sent from those, except from other subdomains of the same domain.
func (mw *Middleware) SameOrigin() func(http.Handler) http.Handler {
	protection := http.NewCrossOriginProtection()
	for _, origin := range mw.app.Config.CORS_Allowed_Origins {
		if err := protection.AddTrustedOrigin(origin); err != nil {
			mw.app.Logger.Warn().Err(err).Str("origin", origin).Msg("Ignoring this allowed origin for changes")
		}
	}
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSONError(w, http.StatusForbidden, "Requests from other websites are not allowed", getRequestID(r.Context()))
	}))
	return protection.Handler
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

// ClientNetwork returns the client address for use in rate limits. IPv6 clients
// are grouped by /64, as one customer can normally use every address in it.
func ClientNetwork(r *http.Request) string {
	ip := net.ParseIP(getClientIP(r))
	if ip == nil || ip.To4() != nil {
		return getClientIP(r)
	}
	return ip.Mask(net.CIDRMask(64, 128)).String()
}

func writeJSONError(w http.ResponseWriter, status int, message, requestID string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	response := fmt.Sprintf(`{"success":false,"error":"%s","request_id":"%s"}`, message, requestID)
	w.Write([]byte(response))
}
