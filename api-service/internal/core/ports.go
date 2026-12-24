package core

import (
	"azlo-goboiler/internal/models"
	"context"
	"errors"
)

// ErrUserExists means the username or email is already taken.
var ErrUserExists = errors.New("user with this email or username already exists")

// Reasons to refuse a change of access. The texts are shown to the user.
var (
	ErrForbidden       = errors.New("you do not have access to this")
	ErrUserNotFound    = errors.New("user not found")
	ErrWorksElsewhere  = errors.New("this person also works at a location you do not manage, so ask a superadmin")
	ErrNeedsLocation   = errors.New("an employee must have at least one location")
	ErrLastSuperadmin  = errors.New("this is the last superadmin, so give someone else that role first")
	ErrUnknownLocation = errors.New("unknown location")
	ErrLocationExists  = errors.New("a location with this name already exists")
	ErrHasAccount      = errors.New("this email already has an account")
	ErrInvalidInvite   = errors.New("this invite has been used, cancelled or has expired")
	ErrLocationInUse   = errors.New("people still belong to this location, so move them first")
)

// UserRepository defines direct database operations.
type UserRepository interface {
	// Auth & Basic
	Create(ctx context.Context, user *models.User) error
	GetByID(ctx context.Context, id string) (*models.User, error)
	GetByEmailOrUsername(ctx context.Context, email, username string) (*models.User, error)

	// User Management
	Update(ctx context.Context, user *models.User) error
	// UpdatePassword also raises the session version and returns the new one.
	UpdatePassword(ctx context.Context, userID, hash string) (int, error)
	SessionValid(ctx context.Context, userID string, version int) (bool, error)
	// UpdateLastLogin also adds the login to the activity log.
	UpdateLastLogin(ctx context.Context, userID string) error
	Role(ctx context.Context, userID string) (string, error)
	Locations(ctx context.Context, userID string) ([]models.Location, error)
}

// AccessStore manages roles and locations. Superadmins manage everyone, and
// admins manage the users at their own locations: each method that takes a
// viewer returns and changes only what that user may.
type AccessStore interface {
	Overview(ctx context.Context, viewerID string) (*models.Overview, error)
	Users(ctx context.Context, viewerID string, filter models.UserFilter, limit, offset int) (users []models.User, total int, err error)
	SetAccess(ctx context.Context, viewerID, userID string, req models.UpdateAccessRequest) error
	Locations(ctx context.Context, viewerID string) ([]models.LocationSummary, error)
	CreateLocation(ctx context.Context, viewerID string, location models.Location) error
	RenameLocation(ctx context.Context, viewerID string, location models.Location) error
	DeleteLocation(ctx context.Context, viewerID, id string) error

	Invites(ctx context.Context, viewerID string) ([]models.Invite, error)
	CreateInvite(ctx context.Context, viewerID string, invite models.Invite, tokenHash []byte) error
	CancelInvite(ctx context.Context, viewerID, id string) error
	// These two are for the invited person, who is not logged in.
	InviteEmail(ctx context.Context, tokenHash []byte) (string, error)
	AcceptInvite(ctx context.Context, tokenHash []byte, user models.User) error

	RegistrationOpen(ctx context.Context, fallback bool) (bool, error)
	SetRegistration(ctx context.Context, viewerID string, open bool) error

	Activity(ctx context.Context, before int64, limit int) ([]models.Activity, error)
}

// UserService defines the business logic.
type UserService interface {
	// Auth
	Register(ctx context.Context, req models.RegisterRequest) (*models.RegisterResponse, error)
	Login(ctx context.Context, req models.LoginRequest) (*models.LoginResponse, error)

	SessionValid(ctx context.Context, userID string, version int) (bool, error)

	// User Management
	GetProfile(ctx context.Context, userID string) (*models.User, error)
	UpdateProfile(ctx context.Context, userID string, req models.UpdateUserRequest) error
	ChangePassword(ctx context.Context, userID string, req models.ChangePasswordRequest) (*models.LoginResponse, error)
	Role(ctx context.Context, userID string) (string, error)
}
