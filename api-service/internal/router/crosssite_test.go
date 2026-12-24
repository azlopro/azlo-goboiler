package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// A page on a sister subdomain is "same-site", so the browser sends the session
// cookie along. It must still not be able to change anything.
func TestOtherWebsitesCannotChangeAnything(t *testing.T) {
	s := newTestServer(t)
	s.app.Config.CORS_Allowed_Origins = []string{"https://app.example.com"}
	s.handler = Setup(s.app)
	super := s.member("superadmin")
	create := func(headers map[string]string) int {
		r := httptest.NewRequest("POST", "https://api.example.com/api/v1/admin/locations", strings.NewReader(`{"name":"Site `+uuid.NewString()+`"}`))
		r.Header.Set("Content-Type", "text/plain") // Needs no permission from CORS
		r.AddCookie(&http.Cookie{Name: "jwt_token", Value: super.session})
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		s.handler.ServeHTTP(w, r)
		return w.Code
	}
	require.Equal(t, 403, create(map[string]string{"Sec-Fetch-Site": "same-site", "Origin": "https://evil.example.com"}))
	require.Equal(t, 403, create(map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.test"}))
	require.Equal(t, 403, create(map[string]string{"Origin": "https://evil.test"}), "older browser")
	require.Equal(t, 200, create(map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "https://api.example.com"}))
	require.Equal(t, 200, create(map[string]string{"Sec-Fetch-Site": "same-site", "Origin": "https://app.example.com"}), "allowed in the configuration")
	require.Equal(t, 200, create(nil), "not a browser")
}

func TestRegistrationIsLimitedPerAddress(t *testing.T) {
	s := newTestServer(t)
	for range registrationsPerMinute {
		s.do("POST", "/auth/register", "", change{})
	}
	require.Equal(t, 429, s.do("POST", "/auth/register", "", change{}).Code)
}

const registrationsPerMinute = 30
