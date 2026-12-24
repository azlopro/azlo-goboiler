package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"azlo-goboiler/internal/database"
	"azlo-goboiler/internal/models"
	"azlo-goboiler/internal/repository"

	"github.com/go-redis/redis/extra/redisotel/v8"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// Logs and traces are read by more people, and copied to more places, than the
// database. If this test fails, a change has started to log something private.
func TestLogsAndTracesHoldNothingPrivate(t *testing.T) {
	spans := tracetest.NewSpanRecorder()
	before := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
	t.Cleanup(func() { otel.SetTracerProvider(before) })

	s := newTestServer(t)
	s.app.Redis.AddHook(redisotel.NewTracingHook())
	var logs bytes.Buffer
	s.app.Logger = zerolog.New(&logs)

	id, name := s.register()
	s.exec("UPDATE auth.users SET role = 'superadmin' WHERE id = $1", id)
	session := sessionCookie(s.login(name, oldPassword))
	require.NotEmpty(t, session)

	const typed = "Typed-in-the-wrong-field1!"
	require.Equal(t, 401, s.login(typed, "Wrong-passw0rd!").Code)
	require.Equal(t, 200, s.do("GET", "/api/v1/admin/users?q=privatesearch", session, nil).Code)
	require.Equal(t, 404, s.do("GET", "/nowhere?q=privatesearch", session, nil).Code)
	require.Equal(t, 409, s.do("POST", "/auth/register", "", change{"username": name, "email": "private@example.com", "password": oldPassword}).Code)
	require.Equal(t, 400, s.do("POST", "/auth/register", "", change{"username": "x", "email": "private", "password": "weakprivate"}).Code)
	w := s.do("POST", invitesPath, session, change{"email": "private@example.com", "role": "user"})
	require.Equal(t, 200, w.Code, w.Body.String())
	var invite struct{ Data models.NewInvite }
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &invite))
	invited := "i" + uuid.NewString()[:8]
	require.Equal(t, 200, s.do("POST", "/auth/invite", "", change{"token": invite.Data.Token}).Code)
	require.Equal(t, 200, s.do("POST", "/auth/invite/accept", "", change{"token": invite.Data.Token, "username": invited, "password": newPassword}).Code)
	t.Cleanup(func() { s.exec("DELETE FROM auth.users WHERE username = $1", invited) })
	require.Equal(t, 200, s.changePassword(session, oldPassword, newPassword).Code)

	var traces bytes.Buffer
	for _, span := range spans.Ended() {
		fmt.Fprintln(&traces, span.Name(), span.Attributes(), span.Events(), span.Status())
	}
	require.Contains(t, logs.String(), "HTTP request processed")
	require.Contains(t, logs.String(), "Login failed")
	require.Contains(t, traces.String(), "auth.users", "database calls must be part of this test")
	require.Contains(t, traces.String(), "login:", "Redis calls must be part of this test")
	for what, private := range map[string]string{
		"a password": oldPassword, "a new password": newPassword, "a refused password": "Wrong-passw0rd", "a weak password": "weakprivate",
		"what was typed as username": "typed-in-the-wrong-field", "a search": "privatesearch", "an email": "private@example.com",
		"a username": name, "a session": session, "an invite": invite.Data.Token,
	} {
		for place, text := range map[string][]byte{"logs": logs.Bytes(), "traces": traces.Bytes()} {
			require.NotContains(t, string(bytes.ToLower(text)), string(bytes.ToLower([]byte(private))), "%s hold %s", place, what)
		}
	}
}

func (s *testServer) activity(session, query string) (lines []models.Activity, more bool) {
	s.t.Helper()
	w := s.do("GET", "/api/v1/admin/activity"+query, session, nil)
	require.Equal(s.t, 200, w.Code, w.Body.String())
	var resp struct {
		Data struct {
			Activity []models.Activity
			More     bool
		}
	}
	require.NoError(s.t, json.Unmarshal(w.Body.Bytes(), &resp))
	return resp.Data.Activity, resp.Data.More
}

func TestActivityLogShowsWhoDidWhat(t *testing.T) {
	s := newTestServer(t)
	here := s.location()
	super, user := s.member("superadmin"), s.member("user")
	t.Cleanup(func() { s.exec("DELETE FROM auth.settings") }) // Runs before the database is closed
	path := "/api/v1/admin/locations"
	name := "Site " + uuid.NewString()

	ok := func(method, path string, body change) []byte {
		t.Helper()
		w := s.do(method, path, super.session, body)
		require.Equal(t, 200, w.Code, w.Body.String())
		return w.Body.Bytes()
	}
	ok("PATCH", usersPath+user.id, change{"role": "admin", "location_ids": []string{here}, "is_active": false})
	ok("PATCH", usersPath+user.id, change{"role": "admin", "location_ids": []string{here}, "is_active": false}) // No change, so no line
	ok("PATCH", usersPath+user.id, change{"location_ids": []string{}, "is_active": true})
	var made struct{ Data models.Location }
	require.NoError(t, json.Unmarshal(ok("POST", path, change{"name": name}), &made))
	ok("PATCH", path+"/"+made.Data.ID, change{"name": name + "!"})
	ok("DELETE", path+"/"+made.Data.ID, nil)
	ok("PATCH", "/api/v1/admin/settings", change{"registration": false})
	ok("PATCH", "/api/v1/admin/settings", change{"registration": true})
	var invite struct{ Data models.NewInvite }
	require.NoError(t, json.Unmarshal(ok("POST", invitesPath, change{"email": name[5:15] + "@example.com", "role": "user"}), &invite))
	ok("DELETE", invitesPath+"/"+invite.Data.ID, nil)
	ok("PUT", "/api/v1/profile", change{"email": name[5:15] + "@example.org"})

	type line struct {
		action, target string
		details        map[string]any
	}
	var got []line
	lines, _ := s.activity(super.session, "")
	for _, a := range lines {
		if a.Actor == nil || *a.Actor != super.name {
			continue // From other tests
		}
		target := ""
		if a.Target != nil {
			target = *a.Target
		}
		got = append(got, line{a.Action, target, a.Details})
	}
	none, site := map[string]any{}, "Site "+here
	require.Equal(t, []line{ // Newest first
		{"profile_changed", "", map[string]any{"fields": []any{"email"}}},
		{"invite_cancelled", "", map[string]any{"role": "user"}},
		{"invite_created", "", map[string]any{"role": "user"}},
		{"registration_opened", "", none},
		{"registration_closed", "", none},
		{"location_deleted", "", map[string]any{"name": name + "!"}},
		{"location_renamed", "", map[string]any{"from": name, "to": name + "!"}},
		{"location_created", "", map[string]any{"name": name}},
		{"locations_changed", user.name, map[string]any{"added": nil, "removed": []any{site}}},
		{"reactivated", user.name, none},
		{"locations_changed", user.name, map[string]any{"added": []any{site}, "removed": nil}},
		{"deactivated", user.name, none},
		{"role_changed", user.name, map[string]any{"from": "user", "to": "admin"}},
		{"login", "", none},
		{"registered", "", none},
	}, got)

	// From the command line there is no actor
	require.NoError(t, repository.NewAccessRepository(s.app.DB).MakeSuperadmin(context.Background(), user.name))
	lines, _ = s.activity(super.session, "")
	i := 0
	for i < len(lines) && (lines[i].Target == nil || *lines[i].Target != user.name) {
		i++
	}
	require.Less(t, i, len(lines))
	require.Nil(t, lines[i].Actor)
	require.Equal(t, "role_changed", lines[i].Action)
}

func TestRefusedChangesAreNotInTheActivityLog(t *testing.T) {
	s := newTestServer(t)
	admin, super := s.member("admin", s.location()), s.member("superadmin")
	count := func() (n int) {
		require.NoError(t, s.app.DB.QueryRow(context.Background(), "SELECT count(*) FROM auth.activity WHERE actor_id = $1", admin.id).Scan(&n))
		return n
	}
	before := count()
	require.Equal(t, 404, s.patch(admin, super, change{"is_active": false}))
	require.Equal(t, 403, s.do("PATCH", "/api/v1/admin/settings", admin.session, change{"registration": false}).Code)
	require.Equal(t, before, count())
}

func TestActivityLogPagesAndCannotBeChanged(t *testing.T) {
	s := newTestServer(t)
	super := s.member("superadmin")
	ctx := context.Background()
	old := uuid.NewString()
	s.exec("INSERT INTO auth.activity (at, action, actor_id) SELECT now() - interval '364 days', 'login', $1 FROM generate_series(1, 120)", old)
	s.exec("INSERT INTO auth.activity (at, action, actor_id) VALUES (now() - interval '366 days', 'login', $1)", old)

	first, more := s.activity(super.session, "")
	require.Len(t, first, 50)
	require.True(t, more)
	require.Equal(t, "Deleted user", *first[0].Actor)
	second, _ := s.activity(super.session, fmt.Sprintf("?before=%d", first[49].ID))
	require.Len(t, second, 50)
	require.Less(t, second[0].ID, first[49].ID)
	last, more := s.activity(super.session, "?before=1")
	require.Empty(t, last)
	require.False(t, more)
	for _, bad := range []string{"0", "-1", "x", "1x"} {
		require.Equal(t, 400, s.do("GET", "/api/v1/admin/activity?before="+bad, super.session, nil).Code, bad)
	}

	for _, sql := range []string{"UPDATE auth.activity SET action = 'x'", "DELETE FROM auth.activity", "TRUNCATE auth.activity"} {
		_, err := s.app.DB.Exec(ctx, sql)
		require.Error(t, err, sql)
	}
	require.NoError(t, database.DeleteOldActivity(ctx, s.app.DB))
	var left int
	require.NoError(t, s.app.DB.QueryRow(ctx, "SELECT count(*) FROM auth.activity WHERE actor_id = $1", old).Scan(&left))
	require.Equal(t, 120, left, "only lines over a year old are deleted")
}
