package handlers

import (
	"azlo-goboiler/internal/core"
	"azlo-goboiler/internal/middleware"
	"azlo-goboiler/internal/models"
	"azlo-goboiler/internal/validation"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

// Register godoc
// @Summary      Register a new user
// @Description  Creates a new user account with username, email, and password
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        request body models.RegisterRequest true "Registration Info"
// @Success      200  {object}  models.RegisterResponse
// @Failure      400  {object}  map[string]string "Invalid request"
// @Failure      409  {object}  map[string]string "User already exists"
// @Failure      500  {object}  map[string]string "Internal server error"
// @Router       /auth/register [post]
func (h *Handlers) Register(w http.ResponseWriter, r *http.Request) {
	requestID := getRequestID(r.Context())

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
		Str("username", resp.Username).
		Msg("User registered successfully")

	writeSuccess(w, h.app, resp, "User registered successfully")
}

// loginAttemptsPerMinute limits password guessing against a single account.
const loginAttemptsPerMinute = 10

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

	// Validate input
	if err := validation.ValidateStruct(&req); err != nil {
		h.app.Logger.Warn().
			Str("request_id", requestID).
			Err(err).
			Msg("Login validation failed")
		writeError(w, h.app, http.StatusBadRequest, err.Error())
		return
	}

	if h.app.Redis != nil && !middleware.AllowRedis(r.Context(), h.app,
		"login:"+strings.ToLower(req.Username), loginAttemptsPerMinute) {
		writeError(w, h.app, http.StatusTooManyRequests, "Too many login attempts, try again in a minute")
		return
	}

	// Call Service Layer
	resp, err := h.service.Login(r.Context(), req)
	if err != nil {
		h.app.Logger.Warn().
			Str("request_id", requestID).
			Str("username", req.Username).
			Err(err).
			Msg("Login failed")
		writeError(w, h.app, http.StatusUnauthorized, "Invalid credentials")
		return
	}

	h.app.Logger.Info().
		Str("request_id", requestID).
		Str("user_id", resp.User.ID).
		Str("username", resp.User.Username).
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
