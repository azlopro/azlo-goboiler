package router

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"

	"azlo-goboiler/internal/models"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const invitesPath = "/api/v1/admin/invites"

func newEmail() string { return "i" + uuid.NewString() + "@example.com" }

// invite returns the status, and the token if it worked.
func (s *testServer) invite(by member, email, role string, locations ...string) (int, string) {
	s.t.Helper()
	w := s.do("POST", invitesPath, by.session, change{"email": email, "role": role, "location_ids": locations})
	var resp struct{ Data models.NewInvite }
	require.NoError(s.t, json.Unmarshal(w.Body.Bytes(), &resp))
	return w.Code, resp.Data.Token
}

func (s *testServer) mustInvite(by member, email, role string, locations ...string) string {
	s.t.Helper()
	code, token := s.invite(by, email, role, locations...)
	require.Equal(s.t, 200, code)
	require.Len(s.t, token, 26)
	return token
}

func (s *testServer) open(token string) int {
	return s.do("POST", "/auth/invite", "", change{"token": token}).Code
}

func (s *testServer) accept(token string) (code int, username string) {
	username = "n" + strings.ReplaceAll(uuid.NewString(), "-", "")
	return s.do("POST", "/auth/invite/accept", "", change{"token": token, "username": username, "password": newPassword}).Code, username
}

// pending lists the invites a user can see, by email.
func (s *testServer) pending(by member) map[string]models.Invite {
	s.t.Helper()
	w := s.do("GET", invitesPath, by.session, nil)
	require.Equal(s.t, 200, w.Code)
	require.NotContains(s.t, w.Body.String(), "token")
	var resp struct{ Data []models.Invite }
	require.NoError(s.t, json.Unmarshal(w.Body.Bytes(), &resp))
	found := map[string]models.Invite{}
	for _, i := range resp.Data {
		found[i.Email] = i
	}
	return found
}

func TestInvitedEmployeeGetsAccount(t *testing.T) {
	s := newTestServer(t)
	a := s.location()
	admin, email := s.member("admin", a), newEmail()
	s.app.Config.AllowRegistration = false // Invites must work without it
	token := s.mustInvite(admin, email, "", a)

	w := s.do("POST", "/auth/invite", "", change{"token": token})
	require.Contains(t, w.Body.String(), email)
	weak := change{"token": token, "username": "weakling", "password": "password"}
	require.Equal(t, 400, s.do("POST", "/auth/invite/accept", "", weak).Code)
	taken := change{"token": token, "username": admin.name, "password": newPassword}
	require.Equal(t, 409, s.do("POST", "/auth/invite/accept", "", taken).Code, "the invite must survive a taken name")

	code, name := s.accept(token)
	require.Equal(t, 200, code)
	require.Equal(t, 200, s.login(name, newPassword).Code)
	found := s.find(admin, "q="+name)
	require.Len(t, found, 1)
	for _, u := range found {
		require.Equal(t, email, u.Email)
		require.Equal(t, "user", u.Role)
		require.Equal(t, a, u.Locations[0].ID)
	}

	require.Equal(t, 404, s.open(token), "works only once")
	code, _ = s.accept(token)
	require.Equal(t, 404, code)
	require.NotContains(t, s.pending(admin), email)
	code, _ = s.invite(admin, strings.ToUpper(email), "user", a)
	require.Equal(t, 409, code, "already has an account")
}

func TestInviteWorksOnceAtTheSameTime(t *testing.T) {
	s := newTestServer(t)
	token := s.mustInvite(s.member("superadmin"), newEmail(), "user")
	codes := make([]int, 5)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Go(func() { codes[i], _ = s.accept(token) })
	}
	wg.Wait()
	slices.Sort(codes)
	require.Equal(t, []int{200, 404, 404, 404, 404}, codes)
}

func TestAdminsInviteOnlyEmployeesToTheirOwnLocations(t *testing.T) {
	s := newTestServer(t)
	a, b := s.location(), s.location()
	admin, super, user := s.member("admin", a), s.member("superadmin"), s.member("user", a)
	for name, c := range map[string]struct {
		by        member
		role      string
		locations []string
		code      int
	}{
		"admin":               {admin, "admin", []string{a}, 403},
		"superadmin":          {admin, "superadmin", []string{a}, 403},
		"other location":      {admin, "user", []string{b}, 400},
		"own and other":       {admin, "user", []string{a, b}, 400},
		"no location":         {admin, "user", nil, 400},
		"unknown role":        {super, "root", nil, 400},
		"bad location":        {super, "user", []string{"x"}, 400},
		"employee":            {user, "user", []string{a}, 403},
		"superadmin may":      {super, "admin", []string{a, b}, 200},
		"without location is": {super, "user", nil, 200},
	} {
		code, _ := s.invite(c.by, newEmail(), c.role, c.locations...)
		require.Equal(t, c.code, code, name)
	}
	code, _ := s.invite(super, "not an email", "user")
	require.Equal(t, 400, code)
}

func TestAdminsSeeAndCancelOnlyTheirInvites(t *testing.T) {
	s := newTestServer(t)
	a, b := s.location(), s.location()
	admin, super := s.member("admin", a), s.member("superadmin")
	own, both, boss, nowhere := newEmail(), newEmail(), newEmail(), newEmail()
	ownToken := s.mustInvite(super, own, "user", a)
	hidden := map[string]string{
		both: s.mustInvite(super, both, "user", a, b), boss: s.mustInvite(super, boss, "admin", a), nowhere: s.mustInvite(super, nowhere, "user"),
	}
	seen, all := s.pending(admin), s.pending(super)
	require.Len(t, seen, 1)
	require.Contains(t, seen, own)
	for email, token := range hidden {
		require.Contains(t, all, email)
		require.Equal(t, 404, s.do("DELETE", invitesPath+"/"+all[email].ID, admin.session, nil).Code)
		// Inviting the same address must not cancel an invite the admin cannot see
		s.mustInvite(admin, email, "user", a)
		require.Equal(t, 200, s.open(token))
	}
	require.Equal(t, 200, s.do("DELETE", invitesPath+"/"+seen[own].ID, admin.session, nil).Code)
	require.Equal(t, 404, s.open(ownToken))
}

func TestInviteStopsWorking(t *testing.T) {
	s := newTestServer(t)
	a := s.location()
	super := s.member("superadmin")
	for name, stop := range map[string]func(admin member, email string){
		"expired": func(_ member, email string) {
			s.exec("UPDATE auth.invites SET expires_at = now() WHERE email = $1", email)
		},
		"replaced":    func(admin member, email string) { s.mustInvite(admin, strings.ToUpper(email), "user", a) },
		"deactivated": func(admin member, _ string) { require.Equal(t, 200, s.patch(super, admin, change{"is_active": false})) },
		"demoted":     func(admin member, _ string) { require.Equal(t, 200, s.patch(super, admin, change{"role": "user"})) },
		"other location": func(admin member, _ string) {
			require.Equal(t, 200, s.patch(super, admin, change{"location_ids": []string{}}))
		},
	} {
		admin, email := s.member("admin", a), newEmail()
		token := s.mustInvite(admin, email, "user", a)
		require.Equal(t, 200, s.open(token), name)
		stop(admin, email)
		require.Equal(t, 404, s.open(token), name)
		code, _ := s.accept(token)
		require.Equal(t, 404, code, name)
	}
	require.Equal(t, 404, s.open(""))
}
