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
	query := `
		INSERT INTO auth.users (id, username, email, password_hash, created_at, updated_at, is_active) 
		VALUES ($1, $2, $3, $4, $5, $6, $7)`
	_, err := r.db.Exec(ctx, query,
		user.ID, user.Username, user.Email, user.PasswordHash, user.CreatedAt, user.UpdatedAt, user.IsActive)
	return mapUniqueViolation(err)
}

func (r *PostgresUserRepository) GetByID(ctx context.Context, id string) (*models.User, error) {
	var dbu dbUser // Map into internal DB-tagged struct first
	query := `
		SELECT id, username, email, password_hash, is_active, created_at, updated_at, last_login 
		FROM auth.users WHERE id = $1 AND is_active = true`

	err := r.db.QueryRow(ctx, query, id).Scan(
		&dbu.ID, &dbu.Username, &dbu.Email, &dbu.PasswordHash,
		&dbu.IsActive, &dbu.CreatedAt, &dbu.UpdatedAt, &dbu.LastLogin)

	if err != nil {
		return nil, err
	}

	return dbu.toDomain(), nil // Return the clean domain model
}

func (r *PostgresUserRepository) GetByEmailOrUsername(ctx context.Context, email, username string) (*models.User, error) {
	var user models.User
	query := `
		SELECT id, username, email, password_hash, is_active, created_at, updated_at, session_version 
		FROM auth.users WHERE (username = $1 OR email = $2) AND is_active = true`
	err := r.db.QueryRow(ctx, query, username, email).Scan(
		&user.ID, &user.Username, &user.Email, &user.PasswordHash,
		&user.IsActive, &user.CreatedAt, &user.UpdatedAt, &user.SessionVersion)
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
	query := `
		UPDATE auth.users 
		SET username = $1, email = $2, updated_at = $3
		WHERE id = $4 AND is_active = true`
	_, err := r.db.Exec(ctx, query, user.Username, user.Email, time.Now(), user.ID)
	return mapUniqueViolation(err)
}

func (r *PostgresUserRepository) UpdatePassword(ctx context.Context, userID, hash string) (int, error) {
	var version int
	err := r.db.QueryRow(ctx, `
		UPDATE auth.users
		SET password_hash = $1, updated_at = $2, session_version = session_version + 1
		WHERE id = $3 AND is_active = true
		RETURNING session_version`, hash, time.Now(), userID).Scan(&version)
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
	_, err := r.db.Exec(ctx, "UPDATE auth.users SET last_login = $1 WHERE id = $2", time.Now(), userID)
	return err
}

func (r *PostgresUserRepository) List(ctx context.Context, limit, offset int) ([]models.User, error) {
	query := `
		SELECT id, username, email, created_at, last_login 
		FROM auth.users WHERE is_active = true 
		ORDER BY created_at DESC LIMIT $1 OFFSET $2`
	rows, err := r.db.Query(ctx, query, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []models.User
	for rows.Next() {
		var user models.User
		if err := rows.Scan(&user.ID, &user.Username, &user.Email, &user.CreatedAt, &user.LastLogin); err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, nil
}

func (r *PostgresUserRepository) Count(ctx context.Context) (int, error) {
	var count int
	err := r.db.QueryRow(ctx, "SELECT COUNT(*) FROM auth.users WHERE is_active = true").Scan(&count)
	return count, err
}
