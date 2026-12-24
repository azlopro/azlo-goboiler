package handlers

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"azlo-goboiler/internal/models"
	"azlo-goboiler/internal/validation"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"golang.org/x/crypto/bcrypt"
)

const inviteLifetime = 7 * 24 * time.Hour

// Only the hash is stored, so a copy of the database contains no working invites.
func inviteHash(token string) []byte {
	hash := sha256.Sum256([]byte(token))
	return hash[:]
}

// GetInvites lists pending invites
// @Summary      List pending invites
// @Description  Admins see invites for employees at their own locations, superadmins see all
// @Tags         admin
// @Security     Bearer
// @Produce      json
// @Success      200  {object}  []models.Invite
// @Router       /api/v1/admin/invites [get]
func (h *Handlers) GetInvites(w http.ResponseWriter, r *http.Request) {
	invites, err := h.access.Invites(r.Context(), viewer(r))
	if err != nil {
		h.writeAccessError(w, r, err)
		return
	}
	writeSuccess(w, h.app, invites, "Invites retrieved")
}

// CreateInvite makes a link that lets one person create an account
// @Summary      Invite someone
// @Description  Returns a token that works once, for 7 days, and is shown only here. No email is sent. Admins can invite employees to their own locations
// @Tags         admin
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        request body models.InviteRequest true "Who to invite"
// @Success      200  {object}  models.NewInvite
// @Failure      403  {object}  map[string]string "Not allowed"
// @Failure      409  {object}  map[string]string "The email already has an account"
// @Router       /api/v1/admin/invites [post]
func (h *Handlers) CreateInvite(w http.ResponseWriter, r *http.Request) {
	var req models.InviteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, h.app, http.StatusBadRequest, "Invalid request format")
		return
	}
	req.Email = strings.TrimSpace(req.Email)
	if err := validation.ValidateStruct(&req); err != nil {
		writeError(w, h.app, http.StatusBadRequest, err.Error())
		return
	}
	if req.Role == "" {
		req.Role = models.RoleUser
	}
	if !slices.Contains(models.Roles, req.Role) {
		writeError(w, h.app, http.StatusBadRequest, "Unknown role")
		return
	}
	invite := models.Invite{ID: uuid.NewString(), Email: req.Email, Role: req.Role, ExpiresAt: time.Now().Add(inviteLifetime)}
	for _, id := range req.LocationIDs {
		if uuid.Validate(id) != nil {
			writeError(w, h.app, http.StatusBadRequest, "Invalid location")
			return
		}
		invite.Locations = append(invite.Locations, models.Location{ID: id})
	}

	token := rand.Text()
	if err := h.access.CreateInvite(r.Context(), viewer(r), invite, inviteHash(token)); err != nil {
		h.writeAccessError(w, r, err)
		return
	}
	h.app.Logger.Info().
		Str("request_id", getRequestID(r.Context())).
		Str("admin_id", viewer(r)).
		Str("invite_id", invite.ID).
		Str("role", invite.Role).
		Strs("location_ids", req.LocationIDs).
		Msg("Invite created")
	writeSuccess(w, h.app, models.NewInvite{ID: invite.ID, Token: token, ExpiresAt: invite.ExpiresAt}, "Invite created")
}

// CancelInvite stops an invite from working
// @Summary      Cancel an invite
// @Tags         admin
// @Produce      json
// @Security     Bearer
// @Param        id path string true "Invite ID"
// @Success      200  {object}  map[string]string "invite_id"
// @Failure      404  {object}  map[string]string "No such pending invite"
// @Router       /api/v1/admin/invites/{id} [delete]
func (h *Handlers) CancelInvite(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		writeError(w, h.app, http.StatusBadRequest, "Invalid invite ID")
		return
	}
	if err := h.access.CancelInvite(r.Context(), viewer(r), id.String()); err != nil {
		h.writeAccessError(w, r, err)
		return
	}
	h.app.Logger.Info().
		Str("request_id", getRequestID(r.Context())).
		Str("admin_id", viewer(r)).
		Str("invite_id", id.String()).
		Msg("Invite cancelled")
	writeSuccess(w, h.app, map[string]string{"invite_id": id.String()}, "Invite cancelled")
}

// OpenInvite tells an invited person which email the invite is for
// @Summary      Look up an invite
// @Description  A POST, so the token stays out of logs and browser history
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        request body models.OpenInviteRequest true "Token"
// @Success      200  {object}  map[string]string "email"
// @Failure      404  {object}  map[string]string "Used, cancelled or expired"
// @Router       /auth/invite [post]
func (h *Handlers) OpenInvite(w http.ResponseWriter, r *http.Request) {
	var req models.OpenInviteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, h.app, http.StatusBadRequest, "Invalid request format")
		return
	}
	email, err := h.access.InviteEmail(r.Context(), inviteHash(req.Token))
	if err != nil {
		h.writeAccessError(w, r, err)
		return
	}
	writeSuccess(w, h.app, map[string]string{"email": email}, "Invite found")
}

// AcceptInvite creates the invited person's account
// @Summary      Accept an invite
// @Description  Works when registration is closed too. The email, role and locations come from the invite
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        request body models.AcceptInviteRequest true "Token and new login"
// @Success      200  {object}  map[string]string "user_id"
// @Failure      404  {object}  map[string]string "Used, cancelled or expired"
// @Failure      409  {object}  map[string]string "Username taken"
// @Router       /auth/invite/accept [post]
func (h *Handlers) AcceptInvite(w http.ResponseWriter, r *http.Request) {
	var req models.AcceptInviteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, h.app, http.StatusBadRequest, "Invalid request format")
		return
	}
	if err := validation.ValidateStruct(&req); err != nil {
		writeError(w, h.app, http.StatusBadRequest, err.Error())
		return
	}
	// Before hashing the password, which is slow on purpose
	hash := inviteHash(req.Token)
	if _, err := h.access.InviteEmail(r.Context(), hash); err != nil {
		h.writeAccessError(w, r, err)
		return
	}
	password, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		h.writeAccessError(w, r, err)
		return
	}
	user := models.User{ID: uuid.NewString(), Username: req.Username, PasswordHash: string(password)}
	if err := h.access.AcceptInvite(r.Context(), hash, user); err != nil {
		h.writeAccessError(w, r, err)
		return
	}
	h.app.Logger.Info().
		Str("request_id", getRequestID(r.Context())).
		Str("user_id", user.ID).
		Msg("Invite accepted")
	writeSuccess(w, h.app, map[string]string{"user_id": user.ID}, "Account created")
}

// UpdateSettings changes who can sign up
// @Summary      Change settings
// @Description  Needs the superadmin role
// @Tags         admin
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        request body models.SettingsRequest true "Settings"
// @Success      200  {object}  map[string]bool
// @Router       /api/v1/admin/settings [patch]
func (h *Handlers) UpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req models.SettingsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Registration == nil {
		writeError(w, h.app, http.StatusBadRequest, "Invalid request format")
		return
	}
	if err := h.access.SetRegistration(r.Context(), viewer(r), *req.Registration); err != nil {
		h.writeAccessError(w, r, err)
		return
	}
	h.app.Logger.Info().
		Str("request_id", getRequestID(r.Context())).
		Str("admin_id", viewer(r)).
		Bool("registration", *req.Registration).
		Msg("Settings changed")
	writeSuccess(w, h.app, map[string]bool{"registration": *req.Registration}, "Settings saved")
}
