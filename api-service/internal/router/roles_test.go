package router

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"testing"

	"azlo-goboiler/internal/core"
	"azlo-goboiler/internal/models"
	"azlo-goboiler/internal/repository"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const usersPath = "/api/v1/admin/users/"

type member struct{ id, name, session string }
type change map[string]any

func (s *testServer) exec(sql string, args ...any) {
	s.t.Helper()
	_, err := s.app.DB.Exec(context.Background(), sql, args...)
	require.NoError(s.t, err)
}

func (s *testServer) location() string {
	s.t.Helper()
	id := uuid.NewString()
	s.exec("INSERT INTO auth.locations (id, name) VALUES ($1, $2)", id, "Site "+id)
	return id
}

func (s *testServer) member(role string, locations ...string) member {
	s.t.Helper()
	id, name := s.register()
	s.exec("UPDATE auth.users SET role = $1 WHERE id = $2", role, id)
	for _, location := range locations {
		s.exec("INSERT INTO auth.user_locations (user_id, location_id) VALUES ($1, $2)", id, location)
	}
	return member{id, name, sessionCookie(s.login(name, oldPassword))}
}

func (s *testServer) patch(by, target member, c change) int {
	s.t.Helper()
	return s.do("PATCH", usersPath+target.id, by.session, c).Code
}

// find lists what a user can see, by ID.
func (s *testServer) find(by member, query string) map[string]models.User {
	s.t.Helper()
	w := s.do("GET", "/api/v1/admin/users?limit=100&"+query, by.session, nil)
	require.Equal(s.t, 200, w.Code, w.Body.String())
	require.NotContains(s.t, w.Body.String(), "password")
	var resp struct {
		Data struct {
			Users      []models.User
			Pagination models.PaginationMetadata
		}
	}
	require.NoError(s.t, json.Unmarshal(w.Body.Bytes(), &resp))
	found := map[string]models.User{}
	for _, u := range resp.Data.Users {
		found[u.ID] = u
	}
	if resp.Data.Pagination.TotalPages <= 1 {
		require.Equal(s.t, len(found), resp.Data.Pagination.TotalCount, "the count must not reveal hidden users")
	}
	return found
}

// locationsOf reads the real state from the database.
func (s *testServer) locationsOf(m member) (ids []string) {
	s.t.Helper()
	rows, err := s.app.DB.Query(context.Background(), "SELECT location_id::text FROM auth.user_locations WHERE user_id = $1", m.id)
	require.NoError(s.t, err)
	defer rows.Close()
	for rows.Next() {
		var id string
		require.NoError(s.t, rows.Scan(&id))
		ids = append(ids, id)
	}
	return ids
}

func (s *testServer) state(m member) (role string, active bool) {
	s.t.Helper()
	require.NoError(s.t, s.app.DB.QueryRow(context.Background(),
		"SELECT role, is_active FROM auth.users WHERE id = $1", m.id).Scan(&role, &active))
	return role, active
}

func TestEachRouteNeedsItsRole(t *testing.T) {
	s := newTestServer(t)
	here := s.location()
	user, admin, super := s.member("user", here), s.member("admin", here), s.member("superadmin")
	for _, c := range []struct {
		method, path string
		body         change
		admin        int
	}{
		{"GET", "/api/v1/admin/overview", nil, 200},
		{"GET", "/api/v1/admin/users", nil, 200},
		{"GET", "/api/v1/admin/locations", nil, 200},
		{"GET", invitesPath, nil, 200},
		{"PATCH", usersPath + user.id, change{"is_active": true}, 200},
		{"PATCH", usersPath + user.id, change{"role": "user"}, 403},
		{"GET", "/api/v1/admin/db-stats", nil, 403},
		{"GET", "/api/v1/admin/activity", nil, 403},
		{"PATCH", "/api/v1/admin/locations/" + here, change{"name": "Site " + here}, 403},
		{"POST", "/api/v1/admin/locations", change{"name": uuid.NewString()}, 403},
		{"DELETE", "/api/v1/admin/locations/" + s.location(), nil, 403},
	} {
		require.Equal(t, 401, s.do(c.method, c.path, "", c.body).Code, c)
		require.Equal(t, 403, s.do(c.method, c.path, user.session, c.body).Code, c)
		require.Equal(t, c.admin, s.do(c.method, c.path, admin.session, c.body).Code, c)
		require.Equal(t, 200, s.do(c.method, c.path, super.session, c.body).Code, c)
	}
}

func TestAdminSeesOnlyTheirLocations(t *testing.T) {
	s := newTestServer(t)
	a, b, c := s.location(), s.location(), s.location()
	admin := s.member("admin", a, b)
	inA, inC, both, nowhere := s.member("user", a), s.member("user", c), s.member("user", b, c), s.member("user")

	found := s.find(admin, "")
	require.Len(t, found, 3)
	require.Contains(t, found, admin.id)
	require.Contains(t, found, inA.id)
	require.False(t, found[inA.id].Elsewhere)

	// Someone who also works at a location the admin cannot see
	require.Equal(t, []models.Location{{ID: b, Name: "Site " + b}}, found[both.id].Locations)
	require.True(t, found[both.id].Elsewhere)
	require.Empty(t, s.find(admin, "location="+c), "filtering must not reveal who works at a hidden location")
	require.Len(t, s.find(admin, "location="+b), 2)

	for _, hidden := range []member{inC, nowhere} {
		require.Empty(t, s.find(admin, "q="+hidden.name))
		require.Equal(t, 404, s.patch(admin, hidden, change{"is_active": false}))
		require.Equal(t, 404, s.patch(admin, hidden, change{"location_ids": []string{a}}), "cannot pull in people from outside")
	}

	var resp struct{ Data []models.Location }
	require.NoError(t, json.Unmarshal(s.do("GET", "/api/v1/admin/locations", admin.session, nil).Body.Bytes(), &resp))
	require.Len(t, resp.Data, 2)
	require.NotContains(t, s.do("GET", "/api/v1/admin/locations", admin.session, nil).Body.String(), c)

	var overview struct{ Data models.Overview }
	require.NoError(t, json.Unmarshal(s.do("GET", "/api/v1/admin/overview", admin.session, nil).Body.Bytes(), &overview))
	require.Equal(t, 3, overview.Data.Total)
	require.Equal(t, 2, overview.Data.Locations)
	require.Equal(t, 3, overview.Data.Signups[len(overview.Data.Signups)-1].Count)
}

func TestAdminWithoutLocationsSeesNobody(t *testing.T) {
	s := newTestServer(t)
	admin := s.member("admin")
	require.Empty(t, s.find(admin, ""))
	require.Empty(t, s.find(admin, "location=none"))
}

func TestSuperadminSeesEverything(t *testing.T) {
	s := newTestServer(t)
	a := s.location()
	super, user, nowhere := s.member("superadmin"), s.member("user", a), s.member("user")
	require.Contains(t, s.find(super, "q="+user.name), user.id)
	require.Contains(t, s.find(super, "location="+a), user.id)
	require.Contains(t, s.find(super, "location=none&q="+nowhere.name), nowhere.id)
	require.Empty(t, s.find(super, "location=none&q="+user.name))
	require.Contains(t, s.find(super, "q="+user.name+"%40example.com"), user.id, "by email")
	require.Empty(t, s.find(super, "q="+user.name[:10]+"%25"), "wildcards are plain text")
	require.Equal(t, 400, s.do("GET", "/api/v1/admin/users?location=x'--", super.session, nil).Code)
}

func TestAdminCannotReachBeyondTheirRights(t *testing.T) {
	s := newTestServer(t)
	a, b := s.location(), s.location()
	admin := s.member("admin", a)
	user, both, colleague, super := s.member("user", a), s.member("user", a, b), s.member("admin", a), s.member("superadmin", a)

	require.Equal(t, 403, s.patch(admin, admin, change{"role": "superadmin"}))
	require.Equal(t, 403, s.patch(admin, admin, change{"location_ids": []string{a, b}}), "cannot give themselves a location")
	require.Equal(t, 403, s.patch(admin, user, change{"role": "admin"}))
	require.Equal(t, 400, s.patch(admin, user, change{"location_ids": []string{a, b}}), "cannot hand out a location they do not have")
	require.Equal(t, 400, s.patch(admin, user, change{"location_ids": []string{}}), "nobody may disappear from view")
	require.Equal(t, 403, s.patch(admin, both, change{"is_active": false}), "would also lock them out at the other location")
	for _, other := range []member{colleague, super} {
		require.Equal(t, 403, s.patch(admin, other, change{"is_active": false}))
		require.Equal(t, 403, s.patch(admin, other, change{"location_ids": []string{a}}))
	}

	for m, role := range map[member]string{admin: "admin", user: "user", both: "user", colleague: "admin", super: "superadmin"} {
		got, active := s.state(m)
		require.Equal(t, role, got)
		require.True(t, active)
	}
	require.Equal(t, []string{a}, s.locationsOf(admin))
	require.Equal(t, []string{a}, s.locationsOf(user))
}

func TestAdminMovesEmployeesBetweenTheirLocations(t *testing.T) {
	s := newTestServer(t)
	a, b, c := s.location(), s.location(), s.location()
	admin, user, both := s.member("admin", a, b), s.member("user", a), s.member("user", a, c)
	require.Equal(t, 200, s.patch(admin, user, change{"location_ids": []string{b}}))
	require.Equal(t, []string{b}, s.locationsOf(user))

	// The location the admin cannot see is left alone
	require.Equal(t, 200, s.patch(admin, both, change{"location_ids": []string{b}}))
	require.ElementsMatch(t, []string{b, c}, s.locationsOf(both))
	require.Equal(t, 200, s.patch(admin, both, change{"location_ids": []string{}}))
	require.Equal(t, []string{c}, s.locationsOf(both))
	require.Equal(t, 404, s.patch(admin, both, change{"location_ids": []string{a}}), "gone from their locations")
}

func TestAccessChangesWorkAtOnce(t *testing.T) {
	s := newTestServer(t)
	a, b := s.location(), s.location()
	super, admin, user := s.member("superadmin"), s.member("admin", a), s.member("user", a)
	require.Contains(t, s.find(admin, ""), user.id)
	require.Equal(t, 200, s.patch(super, admin, change{"location_ids": []string{b}}))
	require.NotContains(t, s.find(admin, ""), user.id, "the old session must lose the location")
	require.Equal(t, 200, s.patch(super, admin, change{"role": "user"}))
	require.Equal(t, 403, s.do("GET", "/api/v1/admin/users", admin.session, nil).Code)
	require.Equal(t, 200, s.profileStatus(admin.session), "but stay logged in")
}

func TestSuperadminCanStepDownAndKeepALocation(t *testing.T) {
	s := newTestServer(t)
	a := s.location()
	s.member("superadmin")
	super := s.member("superadmin")
	require.Equal(t, 200, s.patch(super, super, change{"role": "admin", "location_ids": []string{a}}))
	require.Equal(t, []string{a}, s.locationsOf(super))
	require.Len(t, s.find(super, ""), 1)
}

func TestUsersCannotGiveThemselvesAccess(t *testing.T) {
	s := newTestServer(t)
	location, name := s.location(), "x"+s.member("user").name
	w := s.do("POST", "/auth/register", "", change{"username": name, "email": name + "@example.com",
		"password": oldPassword, "role": "superadmin", "location_ids": []string{location}, "locations": []string{location}})
	require.Equal(t, 200, w.Code, w.Body.String())
	session := sessionCookie(s.login(name, oldPassword))
	s.do("PUT", "/api/v1/profile", session, change{"username": name, "role": "admin", "location_ids": []string{location}})

	var resp struct{ Data models.User }
	require.NoError(t, json.Unmarshal(s.do("GET", "/api/v1/profile", session, nil).Body.Bytes(), &resp))
	require.Equal(t, "user", resp.Data.Role)
	require.Empty(t, resp.Data.Locations)
}

func TestProfileShowsOwnLocations(t *testing.T) {
	s := newTestServer(t)
	a := s.location()
	var resp struct{ Data models.User }
	require.NoError(t, json.Unmarshal(s.do("GET", "/api/v1/profile", s.member("user", a).session, nil).Body.Bytes(), &resp))
	require.Equal(t, []models.Location{{ID: a, Name: "Site " + a}}, resp.Data.Locations)
}

func TestDeactivatedUserStaysLoggedOut(t *testing.T) {
	s := newTestServer(t)
	a := s.location()
	admin, user := s.member("admin", a), s.member("user", a)
	require.Equal(t, 200, s.patch(admin, user, change{"is_active": false}))
	require.Equal(t, 401, s.profileStatus(user.session))
	require.Equal(t, 401, s.login(user.name, oldPassword).Code)

	require.Equal(t, 200, s.patch(admin, user, change{"is_active": true}))
	require.Equal(t, 401, s.profileStatus(user.session), "sessions from before must not come back")
	require.Equal(t, 200, s.login(user.name, oldPassword).Code)
}

func TestTheLastSuperadminStays(t *testing.T) {
	s := newTestServer(t)
	s.exec("UPDATE auth.users SET role = 'user'")
	super := s.member("superadmin")
	require.Equal(t, 409, s.patch(super, super, change{"role": "admin"}))
	require.Equal(t, 409, s.patch(super, super, change{"is_active": false}))
	role, active := s.state(super)
	require.Equal(t, "superadmin", role)
	require.True(t, active)
}

func TestSuperadminsCannotRemoveEachOtherAtTheSameTime(t *testing.T) {
	s := newTestServer(t)
	repo, role := repository.NewAccessRepository(s.app.DB), models.RoleUser
	for range 20 {
		s.exec("UPDATE auth.users SET role = 'user'")
		ids := []string{s.quickSuperadmin(), s.quickSuperadmin()}
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i := range ids {
			wg.Go(func() {
				errs[i] = repo.SetAccess(context.Background(), ids[i], ids[1-i], models.UpdateAccessRequest{Role: &role})
			})
		}
		wg.Wait()
		// The slower one has lost the role by the time it is their turn
		slices.SortFunc(errs, func(a, _ error) int {
			if a == nil {
				return -1
			}
			return 1
		})
		require.NoError(t, errs[0])
		require.ErrorIs(t, errs[1], core.ErrForbidden)
	}
}

// quickSuperadmin skips password hashing, which would make a loop slow.
func (s *testServer) quickSuperadmin() (id string) {
	s.t.Helper()
	require.NoError(s.t, s.app.DB.QueryRow(context.Background(), `
		INSERT INTO auth.users (id, username, email, password_hash, role)
		SELECT id, left(id::text, 30), id::text, '-', 'superadmin' FROM (SELECT gen_random_uuid() AS id) x RETURNING id`).Scan(&id))
	return id
}

func TestAccessRequestsAreValidated(t *testing.T) {
	s := newTestServer(t)
	super, user := s.member("superadmin"), s.member("user")
	for name, c := range map[string]struct {
		id   string
		body change
		code int
	}{
		"unknown role":     {user.id, change{"role": "root"}, 400},
		"empty role":       {user.id, change{"role": ""}, 400},
		"no change":        {user.id, change{}, 400},
		"bad id":           {"1%27--", change{"role": "admin"}, 400},
		"unknown user":     {uuid.NewString(), change{"role": "admin"}, 404},
		"bad location":     {user.id, change{"location_ids": []string{"x"}}, 400},
		"unknown location": {user.id, change{"role": "admin", "location_ids": []string{uuid.NewString()}}, 400},
	} {
		require.Equal(t, c.code, s.do("PATCH", usersPath+c.id, super.session, c.body).Code, name)
	}
	role, _ := s.state(user)
	require.Equal(t, "user", role, "a rejected request must change nothing")
}

func TestManagingLocations(t *testing.T) {
	s := newTestServer(t)
	super, name := s.member("superadmin"), "Horsens "+uuid.NewString()
	create := func(name string) int {
		return s.do("POST", "/api/v1/admin/locations", super.session, change{"name": name}).Code
	}
	var resp struct{ Data models.Location }
	w := s.do("POST", "/api/v1/admin/locations", super.session, change{"name": "  " + name + " "})
	require.Equal(t, 200, w.Code, w.Body.String())
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.Equal(t, name, resp.Data.Name)
	require.Equal(t, 409, create("HORSENS"+name[7:]), "same name in capitals")
	for _, bad := range []string{"", " x ", "line\nbreak", string(make([]byte, 200))} {
		require.Equal(t, 400, create(bad), "%q", bad)
	}

	path := "/api/v1/admin/locations/" + resp.Data.ID
	require.Equal(t, 200, s.do("PATCH", path, super.session, change{"name": name + " Nord"}).Code)
	user := s.member("user", resp.Data.ID)
	require.Equal(t, 409, s.do("DELETE", path, super.session, nil).Code, "still has people")
	require.Equal(t, 200, s.patch(super, user, change{"location_ids": []string{}}))
	require.Equal(t, 200, s.do("DELETE", path, super.session, nil).Code)
	require.Equal(t, 404, s.do("DELETE", path, super.session, nil).Code)
	require.Equal(t, 404, s.do("PATCH", path, super.session, change{"name": "Gone"}).Code)
}

func TestRegistrationCanBeClosed(t *testing.T) {
	s := newTestServer(t)
	require.JSONEq(t, `{"registration":true}`, options(t, s))
	s.app.Config.AllowRegistration = false
	require.JSONEq(t, `{"registration":false}`, options(t, s))

	// A superadmin's choice counts over the configuration
	t.Cleanup(func() { s.exec("DELETE FROM auth.settings") })
	s.app.Config.AllowRegistration = true
	super, admin := s.member("superadmin"), s.member("admin", s.location())
	set := func(by member, body change) int {
		return s.do("PATCH", "/api/v1/admin/settings", by.session, body).Code
	}
	require.Equal(t, 403, set(admin, change{"registration": false}))
	require.Equal(t, 400, set(super, change{}))
	require.JSONEq(t, `{"registration":true}`, options(t, s))
	require.Equal(t, 200, set(super, change{"registration": false}))
	require.JSONEq(t, `{"registration":false}`, options(t, s))
	w := s.do("POST", "/auth/register", "", map[string]string{
		"username": "latecomer", "email": "latecomer@example.com", "password": oldPassword})
	require.Equal(t, http.StatusForbidden, w.Code)
}

func options(t *testing.T, s *testServer) string {
	var resp struct{ Data json.RawMessage }
	require.NoError(t, json.Unmarshal(s.do("GET", "/auth/options", "", nil).Body.Bytes(), &resp))
	return string(resp.Data)
}
