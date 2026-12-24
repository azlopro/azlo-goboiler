package handlers

import (
	"azlo-goboiler/internal/core"
	"azlo-goboiler/internal/middleware"
	"azlo-goboiler/internal/models"
	"azlo-goboiler/internal/validation"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// AuthOptions tells the login page what it can offer
// @Summary      Login page options
// @Description  Reports whether new users can register themselves
// @Tags         auth
// @Produce      json
// @Success      200  {object}  map[string]bool
// @Router       /auth/options [get]
func (h *Handlers) AuthOptions(w http.ResponseWriter, r *http.Request) {
	open, err := h.access.RegistrationOpen(r.Context(), h.app.Config.AllowRegistration)
	if err != nil {
		h.writeAccessError(w, r, err)
		return
	}
	writeSuccess(w, h.app, map[string]bool{"registration": open}, "Options retrieved")
}

// Register godoc
// @Summary      Register a new user
// @Description  Creates a new user account with username, email, and password
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        request body models.RegisterRequest true "Registration Info"
// @Success      200  {object}  models.RegisterResponse
// @Failure      400  {object}  map[string]string "Invalid request"
// @Failure      403  {object}  map[string]string "Registration is closed"
// @Failure      409  {object}  map[string]string "User already exists"
// @Failure      500  {object}  map[string]string "Internal server error"
// @Router       /auth/register [post]
func (h *Handlers) Register(w http.ResponseWriter, r *http.Request) {
	requestID := getRequestID(r.Context())

	open, err := h.access.RegistrationOpen(r.Context(), h.app.Config.AllowRegistration)
	if err != nil {
		h.writeAccessError(w, r, err)
		return
	}
	if !open {
		writeError(w, h.app, http.StatusForbidden, "Registration is closed")
		return
	}
	if !middleware.AllowRedis(r.Context(), h.app, "register:"+middleware.ClientNetwork(r), registrationsPerMinute) {
		writeError(w, h.app, http.StatusTooManyRequests, "Too many new accounts, try again in a minute")
		return
	}

	var req models.RegisterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.app.Logger.Warn().
			Str("request_id", requestID).
			Err(err).
			Msg("Invalid JSON in registration request")
		writeError(w, h.app, http.StatusBadRequest, "Invalid request format")
		return
	}

	// Validate input
	if err := validation.ValidateStruct(&req); err != nil {
		h.app.Logger.Warn().
			Str("request_id", requestID).
			Err(err).
			Msg("Registration validation failed")
		writeError(w, h.app, http.StatusBadRequest, err.Error())
		return
	}

	// Call Service Layer
	resp, err := h.service.Register(r.Context(), req)
	if err != nil {
		if errors.Is(err, core.ErrUserExists) {
			writeError(w, h.app, http.StatusConflict, err.Error())
			return
		}

		h.app.Logger.Error().
			Str("request_id", requestID).
			Err(err).
			Msg("Registration failed")
		writeError(w, h.app, http.StatusInternalServerError, "Registration failed")
		return
	}

	h.app.Logger.Info().
		Str("request_id", requestID).
		Str("user_id", resp.UserID).
		Msg("User registered successfully")

	writeSuccess(w, h.app, resp, "User registered successfully")
}

// Login attempts allowed per minute
const (
	loginAttemptsPerMinute        = 10  // One address against one account
	loginAttemptsPerMinuteAddress = 30  // One address against all accounts
	loginAttemptsPerMinuteAccount = 100 // All addresses against one account
	registrationsPerMinute        = 30  // One address. Hashing passwords is slow on purpose.
)

// loginAllowed limits password guessing. Attempts stopped by an address limit do
// not count against the account, so one stranger cannot lock its owner out.
func (h *Handlers) loginAllowed(r *http.Request, username string) bool {
	if h.app.Redis == nil {
		return true
	}
	// Hashed, as the keys show up in traces, and people type their password in the
	// username field by mistake
	address, account := middleware.ClientNetwork(r), fmt.Sprintf("%x", sha256.Sum256([]byte(strings.ToLower(username))))
	allow := func(key string, limit int) bool {
		return middleware.AllowRedis(r.Context(), h.app, key, limit)
	}
	return allow("login-address:"+address, loginAttemptsPerMinuteAddress) &&
		allow("login:"+address+":"+account, loginAttemptsPerMinute) &&
		allow("login-account:"+account, loginAttemptsPerMinuteAccount)
}

// Auth handles user authentication via the Service layer
func (h *Handlers) Auth(w http.ResponseWriter, r *http.Request) {
	requestID := getRequestID(r.Context())

	var req models.LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.app.Logger.Warn().
			Str("request_id", requestID).
			Err(err).
			Msg("Invalid JSON in login request")
		writeError(w, h.app, http.StatusBadRequest, "Invalid request format")
		return
	}

	// Phone keyboards often add a space. Trimming first also gives every
	// spelling the same login limit.
	req.Username = strings.TrimSpace(req.Username)

	// Validate input
	if err := validation.ValidateStruct(&req); err != nil {
		h.app.Logger.Warn().
			Str("request_id", requestID).
			Err(err).
			Msg("Login validation failed")
		writeError(w, h.app, http.StatusBadRequest, err.Error())
		return
	}

	if !h.loginAllowed(r, req.Username) {
		writeError(w, h.app, http.StatusTooManyRequests, "Too many login attempts, try again in a minute")
		return
	}

	// Call Service Layer
	resp, err := h.service.Login(r.Context(), req)
	if err != nil {
		h.app.Logger.Warn().
			Str("request_id", requestID).
			Err(err).
			Msg("Login failed") // Never log the username: people type their password there by mistake
		writeError(w, h.app, http.StatusUnauthorized, "Invalid credentials")
		return
	}

	h.app.Logger.Info().
		Str("request_id", requestID).
		Str("user_id", resp.User.ID).
		Msg("User authenticated successfully")

	setSessionCookie(w, resp)

	// Return success response without the token (it's in the cookie)
	writeSuccess(w, h.app, map[string]interface{}{
		"expires_at": resp.ExpiresAt,
		"user":       resp.User,
	}, "Authentication successful")
}

// setSessionCookie stores the login token where page scripts cannot read it.
func setSessionCookie(w http.ResponseWriter, session *models.LoginResponse) {
	http.SetCookie(w, &http.Cookie{
		Name:     "jwt_token",
		Value:    session.Token,
		Expires:  time.Unix(session.ExpiresAt, 0),
		HttpOnly: true,                 // Prevents JS access
		Secure:   true,                 // Only send over HTTPS
		Path:     "/",                  // Available to entire site
		SameSite: http.SameSiteLaxMode, // Good security default
	})
}

// Logout clears the auth cookie and revokes its token, so copies stop working too
func (h *Handlers) Logout(w http.ResponseWriter, r *http.Request) {
	var revokeErr error
	if cookie, err := r.Cookie("jwt_token"); err == nil {
		revokeErr = middleware.RevokeToken(r.Context(), h.app, cookie.Value)
	}

	// Set the cookie to expire in the past
	http.SetCookie(w, &http.Cookie{
		Name:     "jwt_token",
		Value:    "",
		Expires:  time.Now().Add(-time.Hour), // Expire in the past
		HttpOnly: true,
		Secure:   true,
		Path:     "/",
		SameSite: http.SameSiteLaxMode,
	})

	if revokeErr != nil {
		h.app.Logger.Error().Err(revokeErr).Msg("Failed to revoke token on logout")
		writeError(w, h.app, http.StatusServiceUnavailable, "Logged out in this browser only, try again")
		return
	}

	writeSuccess(w, h.app, nil, "Logout successful")
}
