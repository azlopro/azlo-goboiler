package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRequestMetricsAreExported(t *testing.T) {
	s := newTestServer(t)
	// The alert for failed logins needs these before the first one happens
	start := s.do("GET", "/metrics", "", nil).Body.String()
	require.Contains(t, start, `http_request_duration_seconds_count{code="401",method="POST",route="/auth/login"}`)
	require.Contains(t, start, `http_request_duration_seconds_count{code="429",method="POST",route="/auth/login"}`)
	s.do("GET", "/api/v1/profile", "", nil)
	s.do("GET", "/no/such/path-1", "", nil)
	s.do("GET", "/no/such/path-2", "", nil)
	s.do("DELETE", "/health", "", nil)

	// A client can send any method name, so unknown ones must share one label
	r := httptest.NewRequest("GET", "/health", nil)
	r.Method = "MADEUP"
	s.handler.ServeHTTP(httptest.NewRecorder(), r)

	w := s.do("GET", "/metrics", "", nil)
	require.Equal(t, http.StatusOK, w.Code)
	body := w.Body.String()
	for _, want := range []string{
		`http_request_duration_seconds_count{code="401",method="GET",route="/api/v1/profile"}`,
		`http_request_duration_seconds_count{code="404",method="GET",route="unmatched"}`,
		`http_request_duration_seconds_count{code="405",method="DELETE",route="unmatched"}`,
		`http_request_duration_seconds_count{code="405",method="other",route="unmatched"}`,
	} {
		require.Contains(t, body, want)
	}
	require.NotContains(t, body, "path-1", "raw paths would create endless metrics")
	require.NotContains(t, body, "MADEUP")
}
