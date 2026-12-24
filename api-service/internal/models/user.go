// File: internal/models/user.go
package models

import (
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Roles. A new project can add its own here, and use it with
// middleware.RequireRole.
const (
	RoleUser       = "user"       // What every new account gets
	RoleAdmin      = "admin"      // Manages the users at their own locations
	RoleSuperadmin = "superadmin" // Manages everything
)

var Roles = []string{RoleUser, RoleAdmin, RoleSuperadmin}

// Location is a place where people work, such as a shop or an office.
type Location struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// LocationSummary also counts the people at a location.
type LocationSummary struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Users  int    `json:"users"`
	Admins int    `json:"admins"`
}

type LocationRequest struct {
	Name string `json:"name"`
}

// NoLocation finds users who do not have a location yet.
const NoLocation = "none"

type UserFilter struct {
	Search   string // Part of a username or email
	Location string // ID, NoLocation, or empty for all
}

// User represents a user in the system
type User struct {
	ID           string `json:"id" db:"id"`
	Username     string `json:"username" db:"username"`
	Email        string `json:"email" db:"email"`
	PasswordHash string `json:"-" db:"password_hash"` // Never serialize to JSON
	Role         string `json:"role" db:"role"`
	IsActive     bool   `json:"is_active" db:"is_active"`
	// SessionVersion goes up on every password change, which invalidates all
	// tokens issued before it.
	SessionVersion int        `json:"-" db:"session_version"`
	CreatedAt      time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at" db:"updated_at"`
	LastLogin      *time.Time `json:"last_login,omitempty" db:"last_login"`
	// Locations holds only those the viewer may see. Elsewhere means there are more.
	Locations []Location `json:"locations"`
	Elsewhere bool       `json:"elsewhere,omitempty"`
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

// UpdateAccessRequest is an admin's change to a user. Missing fields stay as they are.
type UpdateAccessRequest struct {
	Role        *string   `json:"role,omitempty"`
	IsActive    *bool     `json:"is_active,omitempty"`
	LocationIDs *[]string `json:"location_ids,omitempty"`
}

// Invite lets one person create an account with a given role and locations.
type Invite struct {
	ID        string     `json:"id"`
	Email     string     `json:"email"`
	Role      string     `json:"role"`
	ExpiresAt time.Time  `json:"expires_at"`
	Locations []Location `json:"locations"`
}

type InviteRequest struct {
	Email       string   `json:"email" validate:"required,email,max=100"`
	Role        string   `json:"role,omitempty"` // RoleUser if empty
	LocationIDs []string `json:"location_ids"`
}

// NewInvite holds the token, which cannot be shown again.
type NewInvite struct {
	ID        string    `json:"id"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

type OpenInviteRequest struct {
	Token string `json:"token"`
}

type AcceptInviteRequest struct {
	Token    string `json:"token" validate:"required"`
	Username string `json:"username" validate:"required,min=3,max=50,alphanum"`
	Password string `json:"password" validate:"required,min=8,bcryptlen,password"`
}

type SettingsRequest struct {
	Registration *bool `json:"registration"` // Whether anyone may create an account
}

// Overview holds the key figures on the admin's start page.
type Overview struct {
	Total     int      `json:"total"`
	Active    int      `json:"active"` // Not deactivated
	Admins    int      `json:"admins"` // Including superadmins
	Locations int      `json:"locations"`
	Recent    int      `json:"recent"` // Logged in during the last 7 days
	Signups   []Signup `json:"signups"`
}

// Activity is one line of the activity log. Names are looked up when it is read,
// so it holds no names or emails itself.
type Activity struct {
	ID      int64          `json:"id"`
	At      time.Time      `json:"at"`
	Actor   *string        `json:"actor"`  // Who did it. Null for the command line
	Action  string         `json:"action"` // One of the constants in repository/activity_repo.go
	Target  *string        `json:"target"` // The user it was done to, if any
	Details map[string]any `json:"details"`
}

// Signup counts the new users of one day.
type Signup struct {
	Day   string `json:"day"`
	Count int    `json:"count"`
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
	Role     string `json:"role"`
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
