package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"azlo-goboiler/internal/config"
	"azlo-goboiler/internal/core"
	"azlo-goboiler/internal/models"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// viewer is the ID of the logged-in user. The JWT middleware always sets it.
func viewer(r *http.Request) string {
	return r.Context().Value(config.UserIDKey).(string)
}

// accessErrors are the refusals a user should be told about.
var accessErrors = map[error]int{
	core.ErrForbidden:       http.StatusForbidden,
	core.ErrWorksElsewhere:  http.StatusForbidden,
	core.ErrUserNotFound:    http.StatusNotFound,
	core.ErrUnknownLocation: http.StatusBadRequest,
	core.ErrNeedsLocation:   http.StatusBadRequest,
	core.ErrLastSuperadmin:  http.StatusConflict,
	core.ErrLocationExists:  http.StatusConflict,
	core.ErrLocationInUse:   http.StatusConflict,
	core.ErrHasAccount:      http.StatusConflict,
	core.ErrUserExists:      http.StatusConflict,
	core.ErrInvalidInvite:   http.StatusNotFound,
}

func (h *Handlers) writeAccessError(w http.ResponseWriter, r *http.Request, err error) {
	for known, status := range accessErrors {
		if errors.Is(err, known) {
			writeError(w, h.app, status, known.Error())
			return
		}
	}
	h.app.Logger.Error().Str("request_id", getRequestID(r.Context())).Err(err).Msg("Access request failed")
	writeError(w, h.app, http.StatusInternalServerError, "Something went wrong, try again")
}

// GetUsers lists the users the caller manages
// @Summary      List users
// @Description  Admins see users at their own locations, superadmins see everyone
// @Tags         admin
// @Security     Bearer
// @Param        q        query  string  false  "Part of a username or email"
// @Param        location query  string  false  "Location ID, or none for users without a location"
// @Param        page     query  int     false  "Page number"
// @Param        limit    query  int     false  "Items per page, at most 100"
// @Produce      json
// @Success      200  {object}  []models.User
// @Router       /api/v1/admin/users [get]
func (h *Handlers) GetUsers(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	filter := models.UserFilter{Search: strings.TrimSpace(query.Get("q")), Location: query.Get("location")}
	if len(filter.Search) > 100 {
		writeError(w, h.app, http.StatusBadRequest, "Search text is too long")
		return
	}
	if filter.Location != "" && filter.Location != models.NoLocation && uuid.Validate(filter.Location) != nil {
		writeError(w, h.app, http.StatusBadRequest, "Invalid location")
		return
	}
	page, _ := strconv.Atoi(query.Get("page"))
	page = min(max(page, 1), 1_000_000)
	limit, _ := strconv.Atoi(query.Get("limit"))
	if limit < 1 || limit > 100 {
		limit = 20
	}

	users, total, err := h.access.Users(r.Context(), viewer(r), filter, limit, (page-1)*limit)
	if err != nil {
		h.writeAccessError(w, r, err)
		return
	}
	pages := (total + limit - 1) / limit
	writeSuccess(w, h.app, map[string]interface{}{
		"users": users,
		"pagination": models.PaginationMetadata{
			Page: page, Limit: limit, TotalCount: total, TotalPages: pages, HasNext: page < pages, HasPrev: page > 1,
		},
	}, "Users retrieved successfully")
}

// GetOverview retrieves key figures about the users the caller manages
// @Summary      User figures
// @Description  Totals, and new users per day for the last 30 days
// @Tags         admin
// @Security     Bearer
// @Produce      json
// @Success      200  {object}  models.Overview
// @Router       /api/v1/admin/overview [get]
func (h *Handlers) GetOverview(w http.ResponseWriter, r *http.Request) {
	overview, err := h.access.Overview(r.Context(), viewer(r))
	if err != nil {
		h.writeAccessError(w, r, err)
		return
	}
	writeSuccess(w, h.app, overview, "Overview retrieved")
}

// UpdateAccess changes a user's role, locations, or whether they can log in
// @Summary      Change a user's access
// @Description  Admins can change employees at their own locations, but not roles. The last superadmin cannot be removed
// @Tags         admin
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        id      path string                     true "User ID"
// @Param        request body models.UpdateAccessRequest true "What to change"
// @Success      200  {object}  map[string]string "user_id"
// @Failure      403  {object}  map[string]string "Not allowed"
// @Failure      404  {object}  map[string]string "User not found"
// @Failure      409  {object}  map[string]string "This is the last superadmin"
// @Router       /api/v1/admin/users/{id} [patch]
func (h *Handlers) UpdateAccess(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		writeError(w, h.app, http.StatusBadRequest, "Invalid user ID")
		return
	}
	var req models.UpdateAccessRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, h.app, http.StatusBadRequest, "Invalid request format")
		return
	}
	if req.Role == nil && req.IsActive == nil && req.LocationIDs == nil {
		writeError(w, h.app, http.StatusBadRequest, "Nothing to change")
		return
	}
	if req.Role != nil && !slices.Contains(models.Roles, *req.Role) {
		writeError(w, h.app, http.StatusBadRequest, "Unknown role")
		return
	}
	if req.LocationIDs != nil && slices.ContainsFunc(*req.LocationIDs, func(id string) bool { return uuid.Validate(id) != nil }) {
		writeError(w, h.app, http.StatusBadRequest, "Invalid location")
		return
	}

	if err := h.access.SetAccess(r.Context(), viewer(r), id.String(), req); err != nil {
		h.writeAccessError(w, r, err)
		return
	}
	h.app.Logger.Info().
		Str("request_id", getRequestID(r.Context())).
		Str("admin_id", viewer(r)).
		Str("user_id", id.String()).
		Interface("change", req).
		Msg("User access changed")
	writeSuccess(w, h.app, map[string]string{"user_id": id.String()}, "User updated")
}

// GetLocations lists the locations the caller manages
// @Summary      List locations
// @Description  Admins see their own locations, superadmins see all
// @Tags         admin
// @Security     Bearer
// @Produce      json
// @Success      200  {object}  []models.LocationSummary
// @Router       /api/v1/admin/locations [get]
func (h *Handlers) GetLocations(w http.ResponseWriter, r *http.Request) {
	locations, err := h.access.Locations(r.Context(), viewer(r))
	if err != nil {
		h.writeAccessError(w, r, err)
		return
	}
	writeSuccess(w, h.app, locations, "Locations retrieved")
}

// CreateLocation adds a location
// @Summary      Create a location
// @Description  Needs the superadmin role
// @Tags         admin
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        request body models.LocationRequest true "Name"
// @Success      200  {object}  models.Location
// @Failure      409  {object}  map[string]string "The name is taken"
// @Router       /api/v1/admin/locations [post]
func (h *Handlers) CreateLocation(w http.ResponseWriter, r *http.Request) {
	name, ok := h.locationName(w, r)
	if !ok {
		return
	}
	h.finishLocation(w, r, models.Location{ID: uuid.NewString(), Name: name}, h.access.CreateLocation, "Location created")
}

// RenameLocation changes a location's name
// @Summary      Rename a location
// @Description  Needs the superadmin role
// @Tags         admin
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        id      path string                 true "Location ID"
// @Param        request body models.LocationRequest true "Name"
// @Success      200  {object}  models.Location
// @Router       /api/v1/admin/locations/{id} [patch]
func (h *Handlers) RenameLocation(w http.ResponseWriter, r *http.Request) {
	id, ok := h.locationID(w, r)
	if !ok {
		return
	}
	name, ok := h.locationName(w, r)
	if !ok {
		return
	}
	h.finishLocation(w, r, models.Location{ID: id, Name: name}, h.access.RenameLocation, "Location renamed")
}

// DeleteLocation removes a location without people
// @Summary      Delete a location
// @Description  Only works when nobody belongs to it. Needs the superadmin role
// @Tags         admin
// @Produce      json
// @Security     Bearer
// @Param        id path string true "Location ID"
// @Success      200  {object}  models.Location
// @Failure      409  {object}  map[string]string "People still belong to it"
// @Router       /api/v1/admin/locations/{id} [delete]
func (h *Handlers) DeleteLocation(w http.ResponseWriter, r *http.Request) {
	id, ok := h.locationID(w, r)
	if !ok {
		return
	}
	remove := func(ctx context.Context, viewerID string, l models.Location) error {
		return h.access.DeleteLocation(ctx, viewerID, l.ID)
	}
	h.finishLocation(w, r, models.Location{ID: id}, remove, "Location deleted")
}

func (h *Handlers) locationID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		writeError(w, h.app, http.StatusBadRequest, "Invalid location ID")
		return "", false
	}
	return id.String(), true
}

func (h *Handlers) locationName(w http.ResponseWriter, r *http.Request) (string, bool) {
	var req models.LocationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, h.app, http.StatusBadRequest, "Invalid request format")
		return "", false
	}
	name := strings.TrimSpace(req.Name)
	unprintable := func(c rune) bool { return !unicode.IsPrint(c) }
	if n := utf8.RuneCountInString(name); n < 2 || n > 100 || strings.ContainsFunc(name, unprintable) {
		writeError(w, h.app, http.StatusBadRequest, "The name must be 2 to 100 characters on one line")
		return "", false
	}
	return name, true
}

func (h *Handlers) finishLocation(w http.ResponseWriter, r *http.Request, location models.Location,
	save func(context.Context, string, models.Location) error, message string) {
	err := save(r.Context(), viewer(r), location)
	if errors.Is(err, core.ErrUnknownLocation) {
		writeError(w, h.app, http.StatusNotFound, "Location not found")
		return
	}
	if err != nil {
		h.writeAccessError(w, r, err)
		return
	}
	h.app.Logger.Info().
		Str("request_id", getRequestID(r.Context())).
		Str("admin_id", viewer(r)).
		Str("location_id", location.ID).
		Str("name", location.Name).
		Msg(message)
	writeSuccess(w, h.app, location, message)
}

// GetActivity lists who did what
// @Summary      Activity log
// @Description  Newest first. Needs the superadmin role. Ask for older lines with the last ID as before
// @Tags         admin
// @Security     Bearer
// @Param        before query  int  false  "Only lines older than this ID"
// @Produce      json
// @Success      200  {object}  []models.Activity
// @Router       /api/v1/admin/activity [get]
func (h *Handlers) GetActivity(w http.ResponseWriter, r *http.Request) {
	var before int64
	if text := r.URL.Query().Get("before"); text != "" {
		var err error
		if before, err = strconv.ParseInt(text, 10, 64); err != nil || before < 1 {
			writeError(w, h.app, http.StatusBadRequest, "Invalid position in the list")
			return
		}
	}
	// One more than a page, to know whether there are older lines
	const page = 50
	lines, err := h.access.Activity(r.Context(), before, page+1)
	if err != nil {
		h.writeAccessError(w, r, err)
		return
	}
	more := len(lines) > page
	writeSuccess(w, h.app, map[string]any{"activity": lines[:min(len(lines), page)], "more": more}, "Activity retrieved")
}
