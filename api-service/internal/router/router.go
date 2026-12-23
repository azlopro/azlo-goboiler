package router

import (
	"net/http"
	"time"

	"azlo-goboiler/internal/config"
	"azlo-goboiler/internal/handlers"
	"azlo-goboiler/internal/middleware"
	"azlo-goboiler/internal/repository"
	"azlo-goboiler/internal/service"

	_ "azlo-goboiler/docs"

	"github.com/gorilla/mux"
	"github.com/prometheus/client_golang/prometheus"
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
	h := handlers.New(app, userService)

	mw := middleware.New(app, userService)

	// Apply global middleware in order of execution
	router.Use(mw.RequestID) // First: Add request ID
	router.Use(otelmux.Middleware("go-api-service"))
	router.Use(mw.Recovery)                  // Second: Catch panics
	router.Use(mw.Logging)                   // Third: Log requests
	router.Use(middleware.Security)          // Fourth: Security headers
	router.Use(mw.Timeout(30 * time.Second)) // Fifth: Request timeout
	router.Use(mw.RateLimit)                 // Sixth: Rate limiting
	router.Use(middleware.MaxBody(1 << 20))  // Seventh: 1 MiB request body limit

	// CORS configuration
	c := cors.New(cors.Options{
		AllowedOrigins:   app.Config.CORS_Allowed_Origins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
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
	router.HandleFunc("/health/detailed", h.HealthDetailed).Methods("GET")
	router.Handle("/metrics", promhttp.Handler()).Methods("GET")

	// Public authentication routes
	auth := router.PathPrefix("/auth").Subrouter()
	auth.HandleFunc("/register", h.Register).Methods("POST")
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

	// Database statistics route. There is no admin role yet, so any logged-in
	// user could read it: keep it out of production.
	if app.Config.IsDevelopment() {
		api.HandleFunc("/admin/db-stats", h.GetDatabaseStats).Methods("GET")
	}

	return promhttp.InstrumentHandlerDuration(
		prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "http_request_duration_seconds",
				Help:    "A histogram of request latencies.",
				Buckets: prometheus.DefBuckets,
			},
			[]string{"method"},
		),
		router,
	)
}
