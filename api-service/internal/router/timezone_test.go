package router

import (
	"context"
	"encoding/json"
	"testing"

	"azlo-goboiler/internal/models"

	"github.com/stretchr/testify/require"
)

func TestDaysFollowTheDanishClock(t *testing.T) {
	s := newTestServer(t)
	here := s.location()
	admin, night, evening := s.member("admin", here), s.member("user", here), s.member("user", here)
	// Half an hour after and before midnight in Denmark. After midnight is still yesterday in UTC.
	const midnight = "date_trunc('day', now(), 'Europe/Copenhagen')"
	s.exec("UPDATE auth.users SET created_at = now() - interval '20 days' WHERE id = $1", admin.id)
	s.exec("UPDATE auth.users SET created_at = "+midnight+" + interval '30 minutes' WHERE id = $1", night.id)
	s.exec("UPDATE auth.users SET created_at = "+midnight+" - interval '30 minutes' WHERE id = $1", evening.id)

	var resp struct{ Data models.Overview }
	require.NoError(t, json.Unmarshal(s.do("GET", "/api/v1/admin/overview", admin.session, nil).Body.Bytes(), &resp))
	days := resp.Data.Signups
	require.Len(t, days, 30)
	require.Equal(t, 1, days[29].Count, "today")
	require.Equal(t, 1, days[28].Count, "yesterday")
}

// On the last Sundays of March and October a day has 23 and 25 hours.
func TestDaysAreWholeWhenTheClocksChange(t *testing.T) {
	s := newTestServer(t)
	for _, c := range []struct {
		day   string
		hours int
	}{{"2027-03-27", 24}, {"2027-03-28", 23}, {"2027-03-29", 24}, {"2027-10-31", 25}, {"2027-11-01", 24}} {
		var hours, stored int
		require.NoError(t, s.app.DB.QueryRow(context.Background(), `
			SELECT count(DISTINCT at), extract(epoch FROM ($1::date + 1)::timestamptz - $1::date::timestamptz) / 3600
			FROM generate_series('2027-01-01T00:30Z'::timestamptz, '2027-12-31', interval '1 hour') AS at
			WHERE date_trunc('day', at) = $1::date`, c.day).Scan(&hours, &stored))
		require.Equal(t, c.hours, hours, c.day)
		require.Equal(t, c.hours, stored, c.day)
	}
}
