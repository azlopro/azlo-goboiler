// File: internal/models/user.go
package models

import (
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// User represents a user in the system
type User struct {
	ID           string `json:"id" db:"id"`
	Username     string `json:"username" db:"username"`
	Email        string `json:"email" db:"email"`
	PasswordHash string `json:"-" db:"password_hash"` // Never serialize to JSON
	IsActive     bool   `json:"is_active" db:"is_active"`
	// SessionVersion goes up on every password change, which invalidates all
	// tokens issued before it.
	SessionVersion int        `json:"-" db:"session_version"`
	CreatedAt      time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at" db:"updated_at"`
	LastLogin      *time.Time `json:"last_login,omitempty" db:"last_login"`
}

// SessionClaims is the content of a login token. Tokens without a version are
// read as version 0, the value every account starts with.
type SessionClaims struct {
	jwt.RegisteredClaims
	SessionVersion int `json:"sv"`
}

type UserPreferences struct {
	UserID       string `json:"-" db:"user_id"`
	EmailEnabled bool   `json:"email_enabled" db:"email_enabled"`
	Frequency    string `json:"frequency" db:"frequency"` // e.g., "immediate", "daily"
}

// LoginRequest represents a login request
type LoginRequest struct {
	// Username or email, so it allows the longest email
	Username string `json:"username" validate:"required,min=3,max=100"`
	Password string `json:"password" validate:"required,min=8,max=128"`
}

// RegisterRequest represents a user registration request
type RegisterRequest struct {
	Username string `json:"username" validate:"required,min=3,max=50,alphanum"`
	Email    string `json:"email" validate:"required,email,max=100"`
	Password string `json:"password" validate:"required,min=8,bcryptlen,password"`
}

// UpdateUserRequest represents a user update request
type UpdateUserRequest struct {
	Username *string `json:"username,omitempty" validate:"omitempty,min=3,max=50,alphanum"`
	Email    *string `json:"email,omitempty" validate:"omitempty,email,max=100"`
}

// ChangePasswordRequest represents a password change request
type ChangePasswordRequest struct {
	CurrentPassword string `json:"current_password" validate:"required"`
	NewPassword     string `json:"new_password" validate:"required,min=8,bcryptlen,password"`
}

// RegisterResponse is what the service returns on success
type RegisterResponse struct {
	UserID   string `json:"user_id"`
	Username string `json:"username"`
	Email    string `json:"email"`
}

// LoginResponse is what the service returns on success
type LoginResponse struct {
	Token     string      `json:"token"` // Only if you decide to return it in body
	ExpiresAt int64       `json:"expires_at"`
	User      UserSummary `json:"user"`
}

type UserSummary struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Email    string `json:"email"`
}

type PaginationMetadata struct {
	Page       int  `json:"page"`
	Limit      int  `json:"limit"`
	TotalCount int  `json:"total_count"`
	TotalPages int  `json:"total_pages"`
	HasNext    bool `json:"has_next"`
	HasPrev    bool `json:"has_prev"`
}

// IsHealthy returns true if the user account is active.
// Logic belongs here in the domain model rather than the database query.
func (u *User) IsHealthy() bool {
	return u.IsActive
}
