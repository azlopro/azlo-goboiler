package repository

import (
	"azlo-goboiler/internal/core"
	"azlo-goboiler/internal/models"
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresUserRepository struct {
	db *pgxpool.Pool
}

func NewUserRepository(db *pgxpool.Pool) core.UserRepository {
	return &PostgresUserRepository{db: db}
}

// dbUser is a DTO (Data Transfer Object) specifically for Postgres mapping.
// This allows the domain 'User' struct to remain "clean".
type dbUser struct {
	ID           string     `db:"id"`
	Username     string     `db:"username"`
	Email        string     `db:"email"`
	PasswordHash string     `db:"password_hash"`
	Role         string     `db:"role"`
	IsActive     bool       `db:"is_active"`
	CreatedAt    time.Time  `db:"created_at"`
	UpdatedAt    time.Time  `db:"updated_at"`
	LastLogin    *time.Time `db:"last_login"`
}

// toDomain converts the database object back into a business entity.
func (dbu *dbUser) toDomain() *models.User {
	return &models.User{
		ID:           dbu.ID,
		Username:     dbu.Username,
		Email:        dbu.Email,
		PasswordHash: dbu.PasswordHash,
		Role:         dbu.Role,
		IsActive:     dbu.IsActive,
		CreatedAt:    dbu.CreatedAt,
		UpdatedAt:    dbu.UpdatedAt,
		LastLogin:    dbu.LastLogin,
	}
}

// mapUniqueViolation turns a duplicate username or email into ErrUserExists.
func mapUniqueViolation(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return core.ErrUserExists
	}
	return err
}

// --- Auth & Basic ---

func (r *PostgresUserRepository) Create(ctx context.Context, user *models.User) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO auth.users (id, username, email, password_hash, created_at, updated_at, is_active, role)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			user.ID, user.Username, user.Email, user.PasswordHash, user.CreatedAt, user.UpdatedAt, user.IsActive, user.Role); err != nil {
			return mapUniqueViolation(err)
		}
		return record(ctx, tx, user.ID, ActionRegistered, "", nil)
	})
}

func (r *PostgresUserRepository) GetByID(ctx context.Context, id string) (*models.User, error) {
	var dbu dbUser // Map into internal DB-tagged struct first
	query := `
		SELECT id, username, email, password_hash, role, is_active, created_at, updated_at, last_login
		FROM auth.users WHERE id = $1 AND is_active = true`

	err := r.db.QueryRow(ctx, query, id).Scan(
		&dbu.ID, &dbu.Username, &dbu.Email, &dbu.PasswordHash,
		&dbu.Role, &dbu.IsActive, &dbu.CreatedAt, &dbu.UpdatedAt, &dbu.LastLogin)

	if err != nil {
		return nil, err
	}

	return dbu.toDomain(), nil // Return the clean domain model
}

func (r *PostgresUserRepository) GetByEmailOrUsername(ctx context.Context, email, username string) (*models.User, error) {
	var user models.User
	query := `
		SELECT id, username, email, password_hash, role, is_active, created_at, updated_at, session_version
		FROM auth.users WHERE (username = $1 OR email = $2) AND is_active = true`
	err := r.db.QueryRow(ctx, query, username, email).Scan(
		&user.ID, &user.Username, &user.Email, &user.PasswordHash,
		&user.Role, &user.IsActive, &user.CreatedAt, &user.UpdatedAt, &user.SessionVersion)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &user, nil
}

// --- User Management ---

func (r *PostgresUserRepository) Update(ctx context.Context, user *models.User) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		var username, email string
		err := tx.QueryRow(ctx, "SELECT username, email FROM auth.users WHERE id = $1 AND is_active FOR UPDATE", user.ID).Scan(&username, &email)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.ErrUserNotFound
		}
		if err != nil {
			return err
		}
		// Which fields changed, but not what they were
		changed := []string{}
		if username != user.Username {
			changed = append(changed, "username")
		}
		if email != user.Email {
			changed = append(changed, "email")
		}
		if len(changed) == 0 {
			return nil
		}
		if _, err := tx.Exec(ctx, "UPDATE auth.users SET username = $1, email = $2, updated_at = now() WHERE id = $3",
			user.Username, user.Email, user.ID); err != nil {
			return mapUniqueViolation(err)
		}
		return record(ctx, tx, user.ID, ActionProfileChanged, "", map[string]any{"fields": changed})
	})
}

func (r *PostgresUserRepository) UpdatePassword(ctx context.Context, userID, hash string) (int, error) {
	var version int
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			UPDATE auth.users
			SET password_hash = $1, updated_at = $2, session_version = session_version + 1
			WHERE id = $3 AND is_active = true
			RETURNING session_version`, hash, time.Now(), userID).Scan(&version); err != nil {
			return err
		}
		return record(ctx, tx, userID, ActionPasswordChanged, "", nil)
	})
	return version, err
}

// SessionValid reports whether the user is active and version is still current.
func (r *PostgresUserRepository) SessionValid(ctx context.Context, userID string, version int) (bool, error) {
	var valid bool
	err := r.db.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM auth.users
		WHERE id = $1 AND is_active = true AND session_version = $2)`, userID, version).Scan(&valid)
	return valid, err
}

func (r *PostgresUserRepository) UpdateLastLogin(ctx context.Context, userID string) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE auth.users SET last_login = $1 WHERE id = $2", time.Now(), userID); err != nil {
			return err
		}
		return record(ctx, tx, userID, ActionLogin, "", nil)
	})
}

// Locations lists where a user works, by name.
func (r *PostgresUserRepository) Locations(ctx context.Context, userID string) ([]models.Location, error) {
	rows, err := r.db.Query(ctx, `
		SELECT l.id, l.name FROM auth.user_locations ul JOIN auth.locations l ON l.id = ul.location_id
		WHERE ul.user_id = $1 ORDER BY lower(l.name)`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[models.Location])
}

func (r *PostgresUserRepository) Role(ctx context.Context, userID string) (string, error) {
	var role string
	err := r.db.QueryRow(ctx, "SELECT role FROM auth.users WHERE id = $1 AND is_active = true", userID).Scan(&role)
	return role, err
}
