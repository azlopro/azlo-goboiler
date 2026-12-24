package repository

import (
	"context"

	"azlo-goboiler/internal/models"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// The activity log records who did what, for superadmins. Record your own
// important actions in the same transaction as the change, so that neither can
// happen without the other. Never put passwords, emails, or what someone typed in
// a search or login field in the details. Each action needs a sentence in
// www/assets/activity.js.
const (
	ActionRegistered        = "registered"
	ActionLogin             = "login"
	ActionPasswordChanged   = "password_changed"
	ActionProfileChanged    = "profile_changed"
	ActionRoleChanged       = "role_changed"
	ActionDeactivated       = "deactivated"
	ActionReactivated       = "reactivated"
	ActionLocationsChanged  = "locations_changed"
	ActionLocationCreated   = "location_created"
	ActionLocationRenamed   = "location_renamed"
	ActionLocationDeleted   = "location_deleted"
	ActionInviteCreated     = "invite_created"
	ActionInviteCancelled   = "invite_cancelled"
	ActionInviteAccepted    = "invite_accepted"
	ActionRegistrationOpen  = "registration_opened"
	ActionRegistrationClose = "registration_closed"
)

type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// record adds a line to the activity log. actor and target are user IDs, or empty.
func record(ctx context.Context, db execer, actor, action, target string, details map[string]any) error {
	if details == nil {
		details = map[string]any{}
	}
	_, err := db.Exec(ctx, `
		INSERT INTO auth.activity (actor_id, action, target_id, details)
		VALUES (NULLIF($1, '')::uuid, $2, NULLIF($3, '')::uuid, $4)`, actor, action, target, details)
	return err
}

// Activity lists the newest lines older than the one with ID before, or the
// newest of all if before is 0. It is for superadmins, which the router checks.
func (r *AccessRepository) Activity(ctx context.Context, before int64, limit int) ([]models.Activity, error) {
	rows, err := r.db.Query(ctx, `
		SELECT a.id, a.at, CASE WHEN a.actor_id IS NOT NULL THEN COALESCE(actor.username, 'Deleted user') END, a.action,
			CASE WHEN a.target_id IS NOT NULL THEN COALESCE(target.username, 'Deleted user') END, a.details
		FROM (SELECT * FROM auth.activity WHERE $1 = 0 OR id < $1 ORDER BY id DESC LIMIT $2) a
		LEFT JOIN auth.users actor ON actor.id = a.actor_id
		LEFT JOIN auth.users target ON target.id = a.target_id
		ORDER BY a.id DESC`, before, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[models.Activity])
}
