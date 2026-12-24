package middleware

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"azlo-goboiler/internal/config"

	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
	"github.com/golang-jwt/jwt/v5"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
)

type activeSessions struct{}

func (activeSessions) SessionValid(context.Context, string, int) (bool, error) { return true, nil }

func testApp(t *testing.T) *config.Application {
	client := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { client.Close() })
	return &config.Application{
		Logger: zerolog.Nop(),
		Redis:  client,
		Config: config.Config{App_Secret: strings.Repeat("s", 32), RateLimit: 5},
	}
}

func (activeSessions) Role(context.Context, string) (string, error) { return "user", nil }

func TestAllowRedisCountsRequestsInTheSameSecond(t *testing.T) {
	app := testApp(t)
	allowed := 0
	for i := 0; i < 30; i++ {
		if AllowRedis(context.Background(), app, "k", 5) {
			allowed++
		}
	}
	// Up to 10 if the loop happens to cross a minute boundary.
	assert.GreaterOrEqual(t, allowed, 5)
	assert.LessOrEqual(t, allowed, 10)
}

func TestClientIPIgnoresForwardedFor(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "192.0.2.1:1234"
	r.Header.Set("X-Forwarded-For", "198.51.100.9")
	assert.Equal(t, "192.0.2.1", getClientIP(r))
	r.Header.Set("X-Real-IP", "203.0.113.5")
	assert.Equal(t, "203.0.113.5", getClientIP(r))
}

func TestPanicBehindTimeoutIsRecovered(t *testing.T) {
	mw := New(testApp(t), nil)
	h := mw.Recovery(mw.Timeout(time.Second)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	})))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestTimeoutReturns503(t *testing.T) {
	h := New(testApp(t), nil).Timeout(10 * time.Millisecond)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}

func TestRequestIDRejectsUnsafeValues(t *testing.T) {
	h := New(testApp(t), nil).RequestID(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for in, kept := range map[string]bool{"abc-123": true, `x","admin":"true`: false} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("X-Request-ID", in)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		assert.Equal(t, kept, w.Header().Get("X-Request-ID") == in)
	}
}

func TestMaxBody(t *testing.T) {
	var err error
	h := MaxBody(4)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { _, err = io.ReadAll(r.Body) }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/", strings.NewReader("12345")))
	assert.Error(t, err)
}

func TestJWTRequiresIssuerAndHS256(t *testing.T) {
	app := testApp(t)
	h := New(app, activeSessions{}).JWT(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	exp := jwt.NewNumericDate(time.Now().Add(time.Hour))
	cases := []struct {
		name   string
		method jwt.SigningMethod
		claims jwt.RegisteredClaims
		want   int
	}{
		{"valid", jwt.SigningMethodHS256, jwt.RegisteredClaims{Issuer: config.JWTIssuer, ExpiresAt: exp}, 200},
		{"wrong issuer", jwt.SigningMethodHS256, jwt.RegisteredClaims{Issuer: "other", ExpiresAt: exp}, 401},
		{"wrong method", jwt.SigningMethodHS512, jwt.RegisteredClaims{Issuer: config.JWTIssuer, ExpiresAt: exp}, 401},
		{"no expiry", jwt.SigningMethodHS256, jwt.RegisteredClaims{Issuer: config.JWTIssuer}, 401},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tok, err := jwt.NewWithClaims(c.method, c.claims).SignedString([]byte(app.Config.App_Secret))
			assert.NoError(t, err)
			r := httptest.NewRequest("GET", "/", nil)
			r.AddCookie(&http.Cookie{Name: "jwt_token", Value: tok})
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			assert.Equal(t, c.want, w.Code)
		})
	}
}
