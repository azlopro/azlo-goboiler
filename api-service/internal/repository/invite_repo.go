package repository

import (
	"context"
	"errors"

	"azlo-goboiler/internal/core"
	"azlo-goboiler/internal/models"

	"github.com/jackc/pgx/v5"
)

// seesInvite is true for each invite i that the viewer manages: for admins,
// employees who will only belong to the admin's own locations.
const seesInvite = "(" + viewerRole + " = 'superadmin' OR (" + viewerRole + ` = 'admin' AND i.role = 'user'
	AND EXISTS (SELECT 1 FROM auth.invite_locations il WHERE il.invite_id = i.id)
	AND NOT EXISTS (SELECT 1 FROM auth.invite_locations il JOIN auth.locations l ON l.id = il.location_id
		WHERE il.invite_id = i.id AND NOT ` + seesLocation + `)))`

// Invites lists the pending invites the viewer can see.
func (r *AccessRepository) Invites(ctx context.Context, viewerID string) ([]models.Invite, error) {
	rows, err := r.db.Query(ctx, `
		SELECT i.id, i.email, i.role, i.expires_at,
			COALESCE((SELECT json_agg(json_build_object('id', l.id, 'name', l.name) ORDER BY l.name)
				FROM auth.invite_locations il JOIN auth.locations l ON l.id = il.location_id WHERE il.invite_id = i.id), '[]')
		FROM auth.invites i WHERE i.expires_at > now() AND `+seesInvite+` ORDER BY i.created_at DESC`, viewerID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[models.Invite])
}

// CreateInvite saves an invite. It replaces the pending invites to the same
// address that the viewer can see.
func (r *AccessRepository) CreateInvite(ctx context.Context, viewerID string, invite models.Invite, tokenHash []byte) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if err := lockAccess(ctx, tx); err != nil {
			return err
		}
		var viewer *string // Null if the viewer is gone or deactivated
		if err := tx.QueryRow(ctx, "SELECT "+viewerRole, viewerID).Scan(&viewer); err != nil {
			return err
		}
		ids := make([]string, len(invite.Locations))
		for i, location := range invite.Locations {
			ids[i] = location.ID
		}
		switch {
		case viewer != nil && *viewer == models.RoleSuperadmin:
		case viewer == nil || *viewer != models.RoleAdmin || invite.Role != models.RoleUser:
			return core.ErrForbidden
		case len(ids) == 0:
			return core.ErrNeedsLocation
		}
		if err := checkLocations(ctx, tx, viewerID, ids); err != nil {
			return err
		}
		var taken bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM auth.users WHERE lower(email) = lower($1))", invite.Email).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return core.ErrHasAccount
		}

		if _, err := tx.Exec(ctx, "DELETE FROM auth.invites i WHERE i.expires_at <= now() OR (lower(i.email) = lower($2) AND "+seesInvite+")",
			viewerID, invite.Email); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO auth.invites (id, token_hash, email, role, created_by, expires_at) VALUES ($1, $2, $3, $4, $5, $6)`,
			invite.ID, tokenHash, invite.Email, invite.Role, viewerID, invite.ExpiresAt); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO auth.invite_locations (invite_id, location_id) SELECT DISTINCT $1::uuid, id FROM unnest($2::uuid[]) AS id",
			invite.ID, ids); err != nil {
			return err
		}
		return record(ctx, tx, viewerID, ActionInviteCreated, "", map[string]any{"role": invite.Role})
	})
}

func (r *AccessRepository) CancelInvite(ctx context.Context, viewerID, id string) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		var role string
		err := tx.QueryRow(ctx, "DELETE FROM auth.invites i WHERE i.id = $2 AND "+seesInvite+" RETURNING i.role", viewerID, id).Scan(&role)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.ErrInvalidInvite
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, viewerID, ActionInviteCancelled, "", map[string]any{"role": role})
	})
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// openInvite finds a pending invite. It only counts while the person who made it
// could still make it, so removing an admin also stops their invites.
func openInvite(ctx context.Context, db querier, tokenHash []byte) (invite models.Invite, err error) {
	var inviter string
	err = db.QueryRow(ctx, "SELECT id, created_by FROM auth.invites WHERE token_hash = $1 AND expires_at > now()", tokenHash).Scan(&invite.ID, &inviter)
	if err == nil {
		err = db.QueryRow(ctx, "SELECT i.email, i.role FROM auth.invites i WHERE i.id = $2 AND "+seesInvite, inviter, invite.ID).Scan(&invite.Email, &invite.Role)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		err = core.ErrInvalidInvite
	}
	return invite, err
}

// InviteEmail returns who a pending invite is for.
func (r *AccessRepository) InviteEmail(ctx context.Context, tokenHash []byte) (string, error) {
	invite, err := openInvite(ctx, r.db, tokenHash)
	return invite.Email, err
}

// AcceptInvite creates the user with the email, role and locations of the invite,
// and uses the invite up.
func (r *AccessRepository) AcceptInvite(ctx context.Context, tokenHash []byte, user models.User) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if err := lockAccess(ctx, tx); err != nil {
			return err
		}
		invite, err := openInvite(ctx, tx, tokenHash)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO auth.users (id, username, email, password_hash, role) VALUES ($1, $2, $3, $4, $5)",
			user.ID, user.Username, invite.Email, user.PasswordHash, invite.Role); err != nil {
			return mapUniqueViolation(err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO auth.user_locations (user_id, location_id)
			SELECT $1, location_id FROM auth.invite_locations WHERE invite_id = $2`, user.ID, invite.ID); err != nil {
			return err
		}
		var inviter string
		if err := tx.QueryRow(ctx, "DELETE FROM auth.invites WHERE id = $1 RETURNING created_by", invite.ID).Scan(&inviter); err != nil {
			return err
		}
		return record(ctx, tx, user.ID, ActionInviteAccepted, inviter, map[string]any{"role": invite.Role})
	})
}

// --- Settings ---

// RegistrationOpen reports whether anyone may create an account. The fallback
// counts until a superadmin has made a choice.
func (r *AccessRepository) RegistrationOpen(ctx context.Context, fallback bool) (open bool, err error) {
	err = r.db.QueryRow(ctx, "SELECT COALESCE((SELECT registration FROM auth.settings), $1)", fallback).Scan(&open)
	return open, err
}

// SetRegistration is for superadmins, which the router checks.
func (r *AccessRepository) SetRegistration(ctx context.Context, viewerID string, open bool) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO auth.settings (registration) VALUES ($1) ON CONFLICT (one) DO UPDATE SET registration = $1", open); err != nil {
			return err
		}
		action := ActionRegistrationClose
		if open {
			action = ActionRegistrationOpen
		}
		return record(ctx, tx, viewerID, action, "", nil)
	})
}
