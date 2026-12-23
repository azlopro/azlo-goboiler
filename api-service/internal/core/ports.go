package core

import (
	"azlo-goboiler/internal/models"
	"context"
	"errors"
)

// ErrUserExists means the username or email is already taken.
var ErrUserExists = errors.New("user with this email or username already exists")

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
	UpdateLastLogin(ctx context.Context, userID string) error
	List(ctx context.Context, limit, offset int) ([]models.User, error)
	Count(ctx context.Context) (int, error)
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
	GetUsers(ctx context.Context, page, limit int) ([]models.User, *models.PaginationMetadata, error)
}
