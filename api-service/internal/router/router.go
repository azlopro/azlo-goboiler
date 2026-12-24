package router

import (
	"net/http"
	"time"

	"azlo-goboiler/internal/config"
	"azlo-goboiler/internal/handlers"
	"azlo-goboiler/internal/middleware"
	"azlo-goboiler/internal/models"
	"azlo-goboiler/internal/repository"
	"azlo-goboiler/internal/service"

	_ "azlo-goboiler/docs"

	"github.com/gorilla/mux"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/rs/cors"
	httpSwagger "github.com/swaggo/http-swagger" // Add this import
	"go.opentelemetry.io/contrib/instrumentation/github.com/gorilla/mux/otelmux"
)

func Setup(app *config.Application) http.Handler {
	router := mux.NewRouter()

	// --- Dependency Injection Wiring ---
	// 1. Create Repository
	userRepo := repository.NewUserRepository(app.DB)

	// 2. Create Service
	userService := service.NewUserService(userRepo, &app.Config)

	// 3. Inject into Handlers
	h := handlers.New(app, userService, repository.NewAccessRepository(app.DB))

	mw := middleware.New(app, userService)

	// Apply global middleware in order of execution
	router.Use(middleware.Metrics)
	router.Use(mw.RequestID) // First: Add request ID
	router.Use(middleware.WithoutQuery(otelmux.Middleware("go-api-service")))
	router.Use(mw.Recovery)                  // Second: Catch panics
	router.Use(mw.Logging)                   // Third: Log requests
	router.Use(middleware.Security)          // Fourth: Security headers
	router.Use(mw.Timeout(30 * time.Second)) // Fifth: Request timeout
	router.Use(mw.RateLimit)                 // Sixth: Rate limiting
	router.Use(middleware.MaxBody(1 << 20))  // Seventh: 1 MiB request body limit
	router.Use(mw.SameOrigin())              // Eighth: No changes from other websites

	// CORS configuration
	c := cors.New(cors.Options{
		AllowedOrigins:   app.Config.CORS_Allowed_Origins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Authorization", "Content-Type", "X-Request-ID"},
		ExposedHeaders:   []string{"X-Request-ID"},
		AllowCredentials: true,
		MaxAge:           300, // 5 minutes
	})
	router.Use(c.Handler)

	// API docs describe every route, so they are only served in development
	if app.Config.IsDevelopment() {
		router.PathPrefix("/swagger/").Handler(httpSwagger.Handler(
			httpSwagger.URL("/swagger/doc.json"),
		))
	}
	// Health and monitoring routes (no authentication required)
	router.HandleFunc("/health", h.Health).Methods("GET")
	if app.Config.IsDevelopment() {
		router.HandleFunc("/health/detailed", h.HealthDetailed).Methods("GET")
	}
	router.Handle("/metrics", promhttp.Handler()).Methods("GET")

	// Public authentication routes
	auth := router.PathPrefix("/auth").Subrouter()
	auth.HandleFunc("/options", h.AuthOptions).Methods("GET")
	auth.HandleFunc("/register", h.Register).Methods("POST")
	auth.HandleFunc("/invite", h.OpenInvite).Methods("POST")
	auth.HandleFunc("/invite/accept", h.AcceptInvite).Methods("POST")
	auth.HandleFunc("/login", h.Auth).Methods("POST")
	auth.HandleFunc("/logout", h.Logout).Methods("POST")

	// Protected API routes
	api := router.PathPrefix("/api/v1").Subrouter()
	api.Use(mw.JWT) // JWT authentication required for all /api/v1 routes

	// User management routes
	api.HandleFunc("/profile", h.GetProfile).Methods("GET")
	api.HandleFunc("/profile", h.UpdateProfile).Methods("PUT")
	api.HandleFunc("/password", h.ChangePassword).Methods("PUT")

	// Example protected route
	api.HandleFunc("/protected", h.Protected).Methods("GET")

	// Admin routes. Admins see only their own locations, which the queries enforce.
	admin := api.PathPrefix("/admin").Subrouter()
	admin.Use(mw.RequireRole(models.RoleAdmin, models.RoleSuperadmin))
	admin.HandleFunc("/overview", h.GetOverview).Methods("GET")
	admin.HandleFunc("/users", h.GetUsers).Methods("GET")
	admin.HandleFunc("/users/{id}", h.UpdateAccess).Methods("PATCH")
	admin.HandleFunc("/locations", h.GetLocations).Methods("GET")

	admin.HandleFunc("/invites", h.GetInvites).Methods("GET")
	admin.HandleFunc("/invites", h.CreateInvite).Methods("POST")
	admin.HandleFunc("/invites/{id}", h.CancelInvite).Methods("DELETE")

	super := mw.RequireRole(models.RoleSuperadmin)
	admin.Handle("/locations", super(http.HandlerFunc(h.CreateLocation))).Methods("POST")
	admin.Handle("/locations/{id}", super(http.HandlerFunc(h.RenameLocation))).Methods("PATCH")
	admin.Handle("/locations/{id}", super(http.HandlerFunc(h.DeleteLocation))).Methods("DELETE")
	admin.Handle("/settings", super(http.HandlerFunc(h.UpdateSettings))).Methods("PATCH")
	admin.Handle("/activity", super(http.HandlerFunc(h.GetActivity))).Methods("GET")
	admin.Handle("/db-stats", super(http.HandlerFunc(h.GetDatabaseStats))).Methods("GET")

	// mux skips middleware for requests that match no route, so wrap these here
	router.NotFoundHandler = middleware.Metrics(http.NotFoundHandler())
	router.MethodNotAllowedHandler = middleware.Metrics(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusMethodNotAllowed)
	}))

	return router
}
