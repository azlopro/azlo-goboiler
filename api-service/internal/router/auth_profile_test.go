package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLogin(t *testing.T) {
	s := newTestServer(t)
	_, user := s.register()

	ok := s.login(user, oldPassword)
	require.Equal(t, 200, ok.Code)
	cookie := ok.Result().Cookies()[0]
	require.True(t, cookie.HttpOnly)
	require.True(t, cookie.Secure)
	require.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
	require.NotContains(t, ok.Body.String(), cookie.Value, "token must not be in the body")

	// This address is over 50 characters but within the 100 allowed at registration.
	longName := user + strings.Repeat("x", 10)
	longEmail := longName + "@example.com"
	require.Equal(t, 200, s.do("POST", "/auth/register", "", map[string]string{
		"username": longName, "email": longEmail, "password": oldPassword}).Code)
	require.Equal(t, 200, s.login(longEmail, oldPassword).Code, "login by email")

	wrong, unknown := s.login(user, "Wrong-passw0rd!"), s.login("nosuchuser", "Wrong-passw0rd!")
	require.Equal(t, 401, wrong.Code)
	require.Equal(t, 401, unknown.Code)
	require.Equal(t, wrong.Body.String(), unknown.Body.String(), "must not reveal which users exist")
}

func TestLoginIsRateLimitedPerAccount(t *testing.T) {
	s := newTestServer(t)
	_, user := s.register()
	limited := 0
	for i := 0; i < 25; i++ {
		if s.login(user, "Wrong-passw0rd!").Code == 429 {
			limited++
		}
	}
	require.GreaterOrEqual(t, limited, 5) // Allows for crossing one minute boundary
}

func TestRegisterRejectsBadInput(t *testing.T) {
	s := newTestServer(t)
	cases := map[string][3]string{
		"short username":   {"ab", "a@example.com", oldPassword},
		"html username":    {"<script>", "a@example.com", oldPassword},
		"sql username":     {"a' OR 1=1--", "a@example.com", oldPassword},
		"bad email":        {"validname", "not-an-email", oldPassword},
		"weak password":    {"validname", "a@example.com", "password"},
		"73-byte password": {"validname", "a@example.com", "Ab1!" + strings.Repeat("x", 69)},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, 400, s.do("POST", "/auth/register", "",
				map[string]string{"username": c[0], "email": c[1], "password": c[2]}).Code)
		})
	}
	t.Run("broken json", func(t *testing.T) {
		w := httptest.NewRecorder()
		s.handler.ServeHTTP(w, httptest.NewRequest("POST", "/auth/register", strings.NewReader("{")))
		require.Equal(t, 400, w.Code)
	})
}

func TestConcurrentRegistrationCreatesOneUser(t *testing.T) {
	s := newTestServer(t)
	_, base := s.register()
	body := map[string]string{"username": base + "z", "email": base + "z@example.com", "password": oldPassword}
	codes := make([]int, 5)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Go(func() { codes[i] = s.do("POST", "/auth/register", "", body).Code })
	}
	wg.Wait()
	require.ElementsMatch(t, []int{200, 409, 409, 409, 409}, codes)
}

func TestProfile(t *testing.T) {
	s := newTestServer(t)
	_, user := s.register()
	_, taken := s.register()
	session := sessionCookie(s.login(user, oldPassword))

	w := s.do("GET", "/api/v1/profile", session, nil)
	require.Contains(t, w.Body.String(), user)
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	require.NotContains(t, w.Body.String(), "$2a$", "password hash must never be returned")

	update := func(body map[string]string) int { return s.do("PUT", "/api/v1/profile", session, body).Code }
	require.Equal(t, 400, update(map[string]string{"username": "<b>"}))
	require.Equal(t, 409, update(map[string]string{"username": taken}))
	require.Equal(t, 409, update(map[string]string{"email": taken + "@example.com"}))
	require.Equal(t, 200, update(map[string]string{"username": user + "n"}))
	require.Contains(t, s.do("GET", "/api/v1/profile", session, nil).Body.String(), user+"n")
}

func TestProtectedRoutesRequireLogin(t *testing.T) {
	s := newTestServer(t)
	for _, r := range [][2]string{{"GET", "/profile"}, {"PUT", "/profile"}, {"PUT", "/password"}, {"GET", "/protected"}} {
		require.Equal(t, 401, s.do(r[0], "/api/v1"+r[1], "", nil).Code, r)
		require.Equal(t, 401, s.do(r[0], "/api/v1"+r[1], "garbage", nil).Code, r)
	}
}

func TestLogoutClearsCookie(t *testing.T) {
	s := newTestServer(t)
	c := s.do("POST", "/auth/logout", "", nil).Result().Cookies()[0]
	require.Empty(t, c.Value)
}
