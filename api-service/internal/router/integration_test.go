package router

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"azlo-goboiler/internal/config"
	"azlo-goboiler/internal/database"

	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const (
	oldPassword = "Old-passw0rd!"
	newPassword = "New-passw0rd!"
)

// These tests drive the real routes against a real Postgres. They run only when
// TEST_DATABASE_URL is set, and only on a database whose name ends in "_test".
type testServer struct {
	t       *testing.T
	app     *config.Application
	handler http.Handler
}

func newTestServer(t *testing.T) *testServer {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	db, err := database.ConnectDB(dsn)
	require.NoError(t, err)
	t.Cleanup(db.Close)
	require.True(t, strings.HasSuffix(db.Config().ConnConfig.Database, "_test"),
		"refusing to run: database name must end in _test")
	require.NoError(t, database.InitializeSchema(db))

	client := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { client.Close() })
	app := &config.Application{
		DB: db, Redis: client, Logger: zerolog.Nop(),
		Config: config.Config{
			App_Env: "production", App_Secret: strings.Repeat("s", 32),
			RateLimit: 1000, AllowRegistration: true, JWTExpirationHours: 1,
		},
	}
	return &testServer{t: t, app: app, handler: Setup(app)}
}

func (s *testServer) do(method, path, session string, body any) *httptest.ResponseRecorder {
	s.t.Helper()
	b, err := json.Marshal(body)
	require.NoError(s.t, err)
	r := httptest.NewRequest(method, path, strings.NewReader(string(b)))
	if session != "" {
		r.AddCookie(&http.Cookie{Name: "jwt_token", Value: session})
	}
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	return w
}

func (s *testServer) register() (id, username string) {
	s.t.Helper()
	username = "u" + strings.ReplaceAll(uuid.NewString(), "-", "")
	w := s.do("POST", "/auth/register", "", map[string]string{
		"username": username, "email": username + "@example.com", "password": oldPassword,
	})
	require.Equal(s.t, 200, w.Code, w.Body.String())
	var resp struct {
		Data struct {
			UserID string `json:"user_id"`
		} `json:"data"`
	}
	require.NoError(s.t, json.Unmarshal(w.Body.Bytes(), &resp))
	return resp.Data.UserID, username
}

func (s *testServer) login(username, password string) *httptest.ResponseRecorder {
	return s.do("POST", "/auth/login", "", map[string]string{"username": username, "password": password})
}

func (s *testServer) loginFrom(ip, username, password string) int {
	s.t.Helper()
	b, err := json.Marshal(map[string]string{"username": username, "password": password})
	require.NoError(s.t, err)
	r := httptest.NewRequest("POST", "/auth/login", strings.NewReader(string(b)))
	r.Header.Set("X-Real-IP", ip) // Set by nginx in production
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	return w.Code
}

func (s *testServer) profileStatus(session string) int {
	return s.do("GET", "/api/v1/profile", session, nil).Code
}

func (s *testServer) changePassword(session, current, next string) *httptest.ResponseRecorder {
	return s.do("PUT", "/api/v1/password", session,
		map[string]string{"current_password": current, "new_password": next})
}

func sessionCookie(w *httptest.ResponseRecorder) string {
	for _, c := range w.Result().Cookies() {
		if c.Name == "jwt_token" {
			return c.Value
		}
	}
	return ""
}

func TestPasswordChangeLogsOutOtherSessions(t *testing.T) {
	s := newTestServer(t)
	_, user := s.register()
	mine, other := sessionCookie(s.login(user, oldPassword)), sessionCookie(s.login(user, oldPassword))
	require.Equal(t, 200, s.profileStatus(mine))
	require.Equal(t, 200, s.profileStatus(other))

	w := s.changePassword(mine, oldPassword, newPassword)
	require.Equal(t, 200, w.Code, w.Body.String())

	require.Equal(t, 401, s.profileStatus(other), "other session must be logged out")
	require.Equal(t, 401, s.profileStatus(mine), "the token from before the change must stop working")
	renewed := sessionCookie(w)
	require.NotEmpty(t, renewed, "the user who changed the password gets a new session")
	require.Equal(t, 200, s.profileStatus(renewed))

	require.Equal(t, 401, s.login(user, oldPassword).Code)
	require.Equal(t, 200, s.login(user, newPassword).Code)
}

func TestFailedPasswordChangeKeepsSessions(t *testing.T) {
	s := newTestServer(t)
	_, user := s.register()
	session := sessionCookie(s.login(user, oldPassword))
	require.Equal(t, 401, s.changePassword(session, "Wrong-passw0rd!", newPassword).Code)
	require.Equal(t, 200, s.profileStatus(session))
}

func TestPasswordChangeDoesNotAffectOtherUsers(t *testing.T) {
	s := newTestServer(t)
	_, a := s.register()
	_, b := s.register()
	sessionA, sessionB := sessionCookie(s.login(a, oldPassword)), sessionCookie(s.login(b, oldPassword))
	require.Equal(t, 200, s.changePassword(sessionA, oldPassword, newPassword).Code)
	require.Equal(t, 200, s.profileStatus(sessionB))
}

func TestDeactivatedUserIsLoggedOut(t *testing.T) {
	s := newTestServer(t)
	id, user := s.register()
	session := sessionCookie(s.login(user, oldPassword))
	_, err := s.app.DB.Exec(context.Background(), "UPDATE auth.users SET is_active = false WHERE id = $1", id)
	require.NoError(t, err)
	require.Equal(t, 401, s.profileStatus(session))
}

// Tokens issued before session versions existed must survive the upgrade.
func TestTokenWithoutSessionVersionStillWorks(t *testing.T) {
	s := newTestServer(t)
	id, _ := s.register()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject: id, Issuer: config.JWTIssuer, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}).SignedString([]byte(s.app.Config.App_Secret))
	require.NoError(t, err)
	require.Equal(t, 200, s.profileStatus(token))
}

// A database outage must not look like an expired login.
func TestSessionCheckFailureIsNotUnauthorized(t *testing.T) {
	s := newTestServer(t)
	_, user := s.register()
	session := sessionCookie(s.login(user, oldPassword))
	s.app.DB.Close()
	require.Equal(t, 503, s.profileStatus(session))
}
