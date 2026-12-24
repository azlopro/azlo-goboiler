package repository

import (
	"context"
	"errors"
	"fmt"

	"azlo-goboiler/internal/core"
	"azlo-goboiler/internal/models"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// AccessRepository manages who may see and do what. Every query takes the
// viewer's ID as $1 and checks their role and locations in the same statement,
// so no route can forget to, and changes work at once.
type AccessRepository struct {
	db *pgxpool.Pool
}

func NewAccessRepository(db *pgxpool.Pool) *AccessRepository {
	return &AccessRepository{db: db}
}

const viewerRole = "(SELECT role FROM auth.users WHERE id = $1 AND is_active)"

// seesLocation is true for each location l that the viewer manages. Use the same
// condition for your own tables that belong to a location.
const seesLocation = `(CASE ` + viewerRole + `
	WHEN 'superadmin' THEN true
	WHEN 'admin' THEN EXISTS (SELECT 1 FROM auth.user_locations mine WHERE mine.user_id = $1 AND mine.location_id = l.id)
	ELSE false END)`

// theirLocations are the locations of user u.
const theirLocations = "FROM auth.user_locations ul JOIN auth.locations l ON l.id = ul.location_id WHERE ul.user_id = u.id"

// seesUser is true for each user u that the viewer manages. Superadmins also see
// users without a location. The list of users is made once per query, not once
// per user, which matters with many users.
const seesUser = "(" + viewerRole + ` = 'superadmin' OR u.id IN (
	SELECT theirs.user_id FROM auth.user_locations mine
	JOIN auth.user_locations theirs ON theirs.location_id = mine.location_id
	WHERE mine.user_id = $1 AND ` + viewerRole + " = 'admin'))"

// Overview counts only what the viewer can see.
func (r *AccessRepository) Overview(ctx context.Context, viewerID string) (*models.Overview, error) {
	var o models.Overview
	err := r.db.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE is_active), count(*) FILTER (WHERE is_active AND role <> 'user'),
			count(*) FILTER (WHERE last_login > now() - interval '7 days'),
			(SELECT count(*) FROM auth.locations l WHERE `+seesLocation+`)
		FROM auth.users u WHERE `+seesUser, viewerID).Scan(&o.Total, &o.Active, &o.Admins, &o.Recent, &o.Locations)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx, `
		SELECT to_char(day, 'YYYY-MM-DD'), COALESCE(created.count, 0)
		FROM generate_series(current_date - 29, current_date, interval '1 day') AS day
		LEFT JOIN (
			SELECT date_trunc('day', u.created_at) AS day, count(*) FROM auth.users u
			WHERE u.created_at >= current_date - 29 AND `+seesUser+` GROUP BY 1
		) created USING (day) ORDER BY day`, viewerID)
	if err != nil {
		return nil, err
	}
	o.Signups, err = pgx.CollectRows(rows, pgx.RowToStructByPos[models.Signup])
	return &o, err
}

// Users lists the users the viewer can see, and how many match in total.
func (r *AccessRepository) Users(ctx context.Context, viewerID string, f models.UserFilter, limit, offset int) ([]models.User, int, error) {
	where := seesUser + " AND (strpos(lower(u.username), lower($2)) > 0 OR strpos(lower(u.email), lower($2)) > 0)"
	args := []any{viewerID, f.Search}
	switch f.Location {
	case "":
	case models.NoLocation:
		where += " AND NOT EXISTS (SELECT 1 " + theirLocations + ")"
	default:
		// Without seesLocation, an admin could find out who works at other locations
		where += " AND EXISTS (SELECT 1 " + theirLocations + " AND l.id = $3 AND " + seesLocation + ")"
		args = append(args, f.Location)
	}

	var total int
	if err := r.db.QueryRow(ctx, "SELECT count(*) FROM auth.users u WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	page := fmt.Sprintf(" ORDER BY u.created_at DESC, u.id LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)
	rows, err := r.db.Query(ctx, selectUser+" WHERE "+where+page, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	users, err := pgx.CollectRows(rows, scanUser)
	return users, total, err
}

const selectUser = `
	SELECT u.id, u.username, u.email, u.role, u.is_active, u.created_at, u.updated_at, u.last_login,
		COALESCE((SELECT json_agg(json_build_object('id', l.id, 'name', l.name) ORDER BY l.name) ` + theirLocations + ` AND ` + seesLocation + `), '[]'),
		EXISTS (SELECT 1 ` + theirLocations + ` AND NOT ` + seesLocation + `)
	FROM auth.users u`

func scanUser(row pgx.CollectableRow) (u models.User, err error) {
	err = row.Scan(&u.ID, &u.Username, &u.Email, &u.Role, &u.IsActive, &u.CreatedAt, &u.UpdatedAt, &u.LastLogin,
		&u.Locations, &u.Elsewhere)
	return u, err
}

// lockAccess makes changes to access wait for each other until the transaction
// ends. Otherwise two superadmins could remove one another at the same time.
func lockAccess(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('auth.access'))")
	return err
}

// SetAccess changes a user's role, locations and whether they can log in.
// Superadmins may change everyone. Admins may change only employees at their own
// locations, and never roles.
func (r *AccessRepository) SetAccess(ctx context.Context, viewerID, userID string, req models.UpdateAccessRequest) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if err := lockAccess(ctx, tx); err != nil {
			return err
		}
		var viewer *string // Null if the viewer is gone or deactivated
		if err := tx.QueryRow(ctx, "SELECT "+viewerRole, viewerID).Scan(&viewer); err != nil {
			return err
		}
		if viewer == nil || (*viewer != models.RoleAdmin && *viewer != models.RoleSuperadmin) {
			return core.ErrForbidden
		}

		rows, err := tx.Query(ctx, selectUser+" WHERE u.id = $2 AND "+seesUser, viewerID, userID)
		if err != nil {
			return err
		}
		user, err := pgx.CollectExactlyOneRow(rows, scanUser)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.ErrUserNotFound
		}
		if err != nil {
			return err
		}

		if *viewer != models.RoleSuperadmin {
			switch {
			case req.Role != nil, user.Role != models.RoleUser:
				return core.ErrForbidden
			case req.IsActive != nil && user.Elsewhere:
				return core.ErrWorksElsewhere
			case req.LocationIDs != nil && len(*req.LocationIDs) == 0 && !user.Elsewhere:
				return core.ErrNeedsLocation
			}
		}

		// Before the role, as superadmins can lower their own
		if req.LocationIDs != nil {
			if err := setLocations(ctx, tx, viewerID, userID, *req.LocationIDs); err != nil {
				return err
			}
		}

		// Deactivating also ends the user's sessions
		if _, err := tx.Exec(ctx, `
			UPDATE auth.users SET
				role = COALESCE($2, role),
				is_active = COALESCE($3, is_active),
				session_version = session_version + CASE WHEN is_active AND $3 = false THEN 1 ELSE 0 END,
				updated_at = now()
			WHERE id = $1`, userID, req.Role, req.IsActive); err != nil {
			return err
		}

		if err := recordAccess(ctx, tx, viewerID, user, req); err != nil {
			return err
		}

		var superadminLeft bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM auth.users WHERE role = 'superadmin' AND is_active)").Scan(&superadminLeft); err != nil {
			return err
		}
		if *viewer == models.RoleSuperadmin && !superadminLeft {
			return core.ErrLastSuperadmin
		}
		return nil
	})
}

// recordAccess logs what SetAccess changed. user is how it was before.
func recordAccess(ctx context.Context, tx pgx.Tx, viewerID string, user models.User, req models.UpdateAccessRequest) error {
	if req.Role != nil && *req.Role != user.Role {
		if err := record(ctx, tx, viewerID, ActionRoleChanged, user.ID, map[string]any{"from": user.Role, "to": *req.Role}); err != nil {
			return err
		}
	}
	if req.IsActive != nil && *req.IsActive != user.IsActive {
		action := ActionDeactivated
		if *req.IsActive {
			action = ActionReactivated
		}
		if err := record(ctx, tx, viewerID, action, user.ID, nil); err != nil {
			return err
		}
	}
	if req.LocationIDs == nil {
		return nil
	}
	had := make([]string, len(user.Locations))
	for i, location := range user.Locations {
		had[i] = location.ID
	}
	var added, removed []string
	if err := tx.QueryRow(ctx, `
		SELECT array_agg(name ORDER BY name) FILTER (WHERE id <> ALL($1::uuid[])), array_agg(name ORDER BY name) FILTER (WHERE id <> ALL($2::uuid[]))
		FROM auth.locations WHERE id = ANY($1::uuid[] || $2::uuid[])`, had, *req.LocationIDs).Scan(&added, &removed); err != nil {
		return err
	}
	if len(added)+len(removed) == 0 {
		return nil
	}
	return record(ctx, tx, viewerID, ActionLocationsChanged, user.ID, map[string]any{"added": added, "removed": removed})
}

// checkLocations refuses locations that the viewer does not manage.
func checkLocations(ctx context.Context, tx pgx.Tx, viewerID string, ids []string) error {
	if ids == nil {
		ids = []string{} // Null would match nothing, not even an empty list
	}
	var allowed bool
	err := tx.QueryRow(ctx, `
		SELECT count(*) = (SELECT count(DISTINCT id) FROM unnest($2::uuid[]) AS id)
		FROM auth.locations l WHERE l.id = ANY($2::uuid[]) AND `+seesLocation, viewerID, ids).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return core.ErrUnknownLocation
	}
	return nil
}

// setLocations replaces the user's locations, except those the viewer cannot see.
func setLocations(ctx context.Context, tx pgx.Tx, viewerID, userID string, ids []string) error {
	if err := checkLocations(ctx, tx, viewerID, ids); err != nil {
		return err
	}
	// The viewer's own rows can change here, so decide what they see first
	_, err := tx.Exec(ctx, `
		WITH visible AS MATERIALIZED (SELECT l.id FROM auth.locations l WHERE `+seesLocation+`),
		removed AS (
			DELETE FROM auth.user_locations WHERE user_id = $2 AND location_id <> ALL($3::uuid[])
				AND location_id IN (SELECT id FROM visible))
		INSERT INTO auth.user_locations (user_id, location_id)
		SELECT $2, id FROM visible WHERE id = ANY($3::uuid[]) ON CONFLICT DO NOTHING`, viewerID, userID, ids)
	return err
}

// MakeSuperadmin is for the command line, where there is no viewer to check.
func (r *AccessRepository) MakeSuperadmin(ctx context.Context, username string) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if err := lockAccess(ctx, tx); err != nil {
			return err
		}
		var id, role string
		err := tx.QueryRow(ctx, "SELECT id, role FROM auth.users WHERE username = $1 AND is_active FOR UPDATE", username).Scan(&id, &role)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.ErrUserNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE auth.users SET role = 'superadmin', updated_at = now() WHERE id = $1", id); err != nil {
			return err
		}
		return record(ctx, tx, "", ActionRoleChanged, id, map[string]any{"from": role, "to": models.RoleSuperadmin})
	})
}

// --- Locations ---

// Locations lists the locations the viewer can see, with the number of users.
func (r *AccessRepository) Locations(ctx context.Context, viewerID string) ([]models.LocationSummary, error) {
	rows, err := r.db.Query(ctx, `
		SELECT l.id, l.name, count(u.id) FILTER (WHERE u.role = 'user'), count(u.id) FILTER (WHERE u.role <> 'user')
		FROM auth.locations l
		LEFT JOIN auth.user_locations ul ON ul.location_id = l.id
		LEFT JOIN auth.users u ON u.id = ul.user_id
		WHERE `+seesLocation+` GROUP BY l.id ORDER BY lower(l.name)`, viewerID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[models.LocationSummary])
}

// CreateLocation, RenameLocation and DeleteLocation are for superadmins, which
// the router checks.
func (r *AccessRepository) CreateLocation(ctx context.Context, viewerID string, location models.Location) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO auth.locations (id, name) VALUES ($1, $2)", location.ID, location.Name); err != nil {
			return mapLocationError(err)
		}
		return record(ctx, tx, viewerID, ActionLocationCreated, "", map[string]any{"name": location.Name})
	})
}

func (r *AccessRepository) RenameLocation(ctx context.Context, viewerID string, location models.Location) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		var before string
		err := tx.QueryRow(ctx, "SELECT name FROM auth.locations WHERE id = $1 FOR UPDATE", location.ID).Scan(&before)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.ErrUnknownLocation
		}
		if err != nil || before == location.Name {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE auth.locations SET name = $2 WHERE id = $1", location.ID, location.Name); err != nil {
			return mapLocationError(err)
		}
		return record(ctx, tx, viewerID, ActionLocationRenamed, "", map[string]any{"from": before, "to": location.Name})
	})
}

func (r *AccessRepository) DeleteLocation(ctx context.Context, viewerID, id string) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		var name string
		err := tx.QueryRow(ctx, "DELETE FROM auth.locations WHERE id = $1 RETURNING name", id).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.ErrUnknownLocation
		}
		if err != nil {
			return mapLocationError(err)
		}
		return record(ctx, tx, viewerID, ActionLocationDeleted, "", map[string]any{"name": name})
	})
}

func mapLocationError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505": // Unique violation
			return core.ErrLocationExists
		case "23001", "23503": // Restricted by, or violating, a foreign key
			return core.ErrLocationInUse
		}
	}
	return err
}
