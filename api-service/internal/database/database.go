// File: internal/database/database.go
package database

import (
	"context"
	"fmt"
	"time"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog/log"
)

// DatabaseConfig holds database configuration
type DatabaseConfig struct {
	MaxConns          int32
	MinConns          int32
	MaxConnLifetime   time.Duration
	MaxConnIdleTime   time.Duration
	HealthCheckPeriod time.Duration
	// TimeZone decides when a day begins and ends in queries, summer and winter.
	// Times are stored in UTC no matter what this is.
	TimeZone string
}

// DefaultTimeZone is a name, never "+1", so that summer time follows by itself.
const DefaultTimeZone = "Europe/Copenhagen"

// DefaultDatabaseConfig returns production-ready database configuration
func DefaultDatabaseConfig() *DatabaseConfig {
	return &DatabaseConfig{
		MaxConns:          30,
		MinConns:          5,
		MaxConnLifetime:   time.Hour,
		MaxConnIdleTime:   time.Minute * 30,
		HealthCheckPeriod: time.Minute * 5,
		TimeZone:          DefaultTimeZone,
	}
}

// ConnectDB creates an optimized database connection pool
func ConnectDB(dsn string) (*pgxpool.Pool, error) {
	return ConnectDBWithConfig(dsn, DefaultDatabaseConfig())
}

// ConnectDBWithConfig creates a database connection pool with custom configuration
func ConnectDBWithConfig(dsn string, dbConfig *DatabaseConfig) (*pgxpool.Pool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Parse the DSN
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to parse database DSN: %v", err)
	}
	config.ConnConfig.Tracer = otelpgx.NewTracer()

	// Apply production-ready pool settings
	config.MaxConns = dbConfig.MaxConns
	config.MinConns = dbConfig.MinConns
	config.MaxConnLifetime = dbConfig.MaxConnLifetime
	config.MaxConnIdleTime = dbConfig.MaxConnIdleTime
	config.HealthCheckPeriod = dbConfig.HealthCheckPeriod

	config.ConnConfig.RuntimeParams["timezone"] = dbConfig.TimeZone // An unknown name stops the app here

	// Set up connection hooks for monitoring and initialization
	config.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		// Set up any per-connection configuration
		_, err := conn.Exec(ctx, "SET application_name = 'go-api-boilerplate'")
		if err != nil {
			log.Warn().Err(err).Msg("Failed to set application name")
		}

		log.Debug().Msg("Database connection established")
		return nil
	}

	// Create the connection pool
	dbpool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("unable to connect to database: %v", err)
	}

	// Test the connection
	if err = dbpool.Ping(ctx); err != nil {
		dbpool.Close()
		return nil, fmt.Errorf("database ping failed: %v", err)
	}

	log.Info().
		Int32("max_conns", config.MaxConns).
		Int32("min_conns", config.MinConns).
		Dur("max_conn_lifetime", config.MaxConnLifetime).
		Dur("max_conn_idle_time", config.MaxConnIdleTime).
		Msg("Database connection pool established")

	return dbpool, nil
}

// InitializeSchema creates the necessary database tables
func InitializeSchema(db *pgxpool.Pool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// --- Create Schemas ---
	schemas := []string{
		"CREATE SCHEMA IF NOT EXISTS auth;",     // For users and auth tables
		"CREATE SCHEMA IF NOT EXISTS app_data;", // For shared app data (scrapes, alerts)
	}

	for _, schemaSQL := range schemas {
		if _, err := db.Exec(ctx, schemaSQL); err != nil {
			return fmt.Errorf("failed to create schema: %v", err)
		}
	}

	// --- Auth Schema (Users) ---
	createUsersTable := `
	CREATE TABLE IF NOT EXISTS auth.users (
		id UUID PRIMARY KEY,
		username VARCHAR(50) UNIQUE NOT NULL,
		email VARCHAR(100) UNIQUE NOT NULL,
		password_hash VARCHAR(255) NOT NULL,
		is_active BOOLEAN DEFAULT true,
		created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
		updated_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
		last_login TIMESTAMP WITH TIME ZONE
	);`

	_, err := db.Exec(ctx, createUsersTable)
	if err != nil {
		return fmt.Errorf("failed to create users table: %v", err)
	}

	// Added after the first release, so existing databases need it too
	if _, err := db.Exec(ctx, "ALTER TABLE auth.users ADD COLUMN IF NOT EXISTS session_version INTEGER NOT NULL DEFAULT 0;"); err != nil {
		return fmt.Errorf("failed to add session_version column: %v", err)
	}
	if _, err := db.Exec(ctx, "ALTER TABLE auth.users ADD COLUMN IF NOT EXISTS role VARCHAR(20) NOT NULL DEFAULT 'user';"); err != nil {
		return fmt.Errorf("failed to add role column: %v", err)
	}

	// A location cannot be deleted while people belong to it
	if _, err := db.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS auth.locations (
			id UUID PRIMARY KEY,
			name VARCHAR(100) NOT NULL,
			created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
		);
		CREATE UNIQUE INDEX IF NOT EXISTS idx_locations_name ON auth.locations (lower(name));
		CREATE TABLE IF NOT EXISTS auth.user_locations (
			user_id UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
			location_id UUID NOT NULL REFERENCES auth.locations(id) ON DELETE RESTRICT,
			PRIMARY KEY (user_id, location_id)
		);
		CREATE INDEX IF NOT EXISTS idx_user_locations_location ON auth.user_locations (location_id);`); err != nil {
		return fmt.Errorf("failed to create location tables: %v", err)
	}

	// Invites die with the person who made them. The settings table has one row,
	// once a superadmin has changed something.
	if _, err := db.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS auth.invites (
			id UUID PRIMARY KEY,
			token_hash BYTEA UNIQUE NOT NULL,
			email VARCHAR(100) NOT NULL,
			role VARCHAR(20) NOT NULL,
			created_by UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
			created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
			expires_at TIMESTAMP WITH TIME ZONE NOT NULL
		);
		CREATE TABLE IF NOT EXISTS auth.invite_locations (
			invite_id UUID NOT NULL REFERENCES auth.invites(id) ON DELETE CASCADE,
			location_id UUID NOT NULL REFERENCES auth.locations(id) ON DELETE CASCADE,
			PRIMARY KEY (invite_id, location_id)
		);
		CREATE TABLE IF NOT EXISTS auth.settings (
			one BOOLEAN PRIMARY KEY DEFAULT true CHECK (one),
			registration BOOLEAN NOT NULL
		);`); err != nil {
		return fmt.Errorf("failed to create invite and settings tables: %v", err)
	}

	// The activity log can only be added to. Not even this app can change it or
	// delete lines before they are ActivityDays old. IDs only, and no foreign keys,
	// so it survives a deleted user without keeping their name.
	if _, err := db.Exec(ctx, fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS auth.activity (
			id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
			at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
			actor_id UUID,
			action VARCHAR(50) NOT NULL,
			target_id UUID,
			details JSONB NOT NULL DEFAULT '{}'
		);
		CREATE INDEX IF NOT EXISTS idx_activity_at ON auth.activity (at);
		CREATE OR REPLACE FUNCTION auth.protect_activity() RETURNS TRIGGER AS $$
		BEGIN
			IF TG_OP = 'DELETE' AND OLD.at < now() - interval '%d days' THEN
				RETURN OLD;
			END IF;
			RAISE EXCEPTION 'the activity log cannot be changed';
		END;
		$$ language 'plpgsql';
		CREATE OR REPLACE TRIGGER protect_activity BEFORE UPDATE OR DELETE ON auth.activity
			FOR EACH ROW EXECUTE FUNCTION auth.protect_activity();
		CREATE OR REPLACE TRIGGER protect_activity_truncate BEFORE TRUNCATE ON auth.activity
			FOR EACH STATEMENT EXECUTE FUNCTION auth.protect_activity();`, ActivityDays)); err != nil {
		return fmt.Errorf("failed to create activity table: %v", err)
	}

	// Create indexes for users table
	userIndexes := []string{
		"CREATE INDEX IF NOT EXISTS idx_users_email ON auth.users(email);",
		"CREATE INDEX IF NOT EXISTS idx_users_username ON auth.users(username);",
		"CREATE INDEX IF NOT EXISTS idx_users_created ON auth.users(created_at DESC, id);", // The order of the user list
	}
	for _, indexSQL := range userIndexes {
		if _, err := db.Exec(ctx, indexSQL); err != nil {
			log.Warn().Err(err).Str("sql", indexSQL).Msg("Failed to create user index")
		}
	}

	// Create update trigger for users table
	updateTrigger := `
	CREATE OR REPLACE FUNCTION auth.update_updated_at_column()
	RETURNS TRIGGER AS $$
	BEGIN
		NEW.updated_at = NOW();
		RETURN NEW;
	END;
	$$ language 'plpgsql';

	DROP TRIGGER IF EXISTS update_users_updated_at ON auth.users;
	CREATE TRIGGER update_users_updated_at
		BEFORE UPDATE ON auth.users
		FOR EACH ROW
		EXECUTE FUNCTION auth.update_updated_at_column();`

	if _, err = db.Exec(ctx, updateTrigger); err != nil {
		log.Warn().Err(err).Msg("Failed to create update trigger")
	}

	log.Info().Msg("Database schema initialized successfully")
	return nil
}

// StartConnectionMonitoring starts a goroutine that logs connection pool statistics
func StartConnectionMonitoring(db *pgxpool.Pool) {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()

		for range ticker.C {
			stats := db.Stat()

			log.Info().
				Int32("total_conns", stats.TotalConns()).
				Int32("acquired_conns", stats.AcquiredConns()).
				Int32("idle_conns", stats.IdleConns()).
				Int32("max_conns", stats.MaxConns()).
				Dur("acquire_duration", stats.AcquireDuration()).
				Int64("acquire_count", stats.AcquireCount()).
				Int64("canceled_acquire_count", stats.CanceledAcquireCount()).
				Msg("Database connection pool statistics")
		}
	}()
}

// ActivityDays is how long the activity log is kept.
const ActivityDays = 365

// DeleteOldActivity removes lines from the activity log that are too old to keep.
func DeleteOldActivity(ctx context.Context, db *pgxpool.Pool) error {
	_, err := db.Exec(ctx, "DELETE FROM auth.activity WHERE at < now() - make_interval(days => $1)", ActivityDays)
	return err
}

// StartActivityCleanup deletes old activity now and once a day.
func StartActivityCleanup(db *pgxpool.Pool) {
	go func() {
		for ; ; time.Sleep(24 * time.Hour) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			if err := DeleteOldActivity(ctx, db); err != nil {
				log.Error().Err(err).Msg("Failed to delete old activity")
			}
			cancel()
		}
	}()
}

// HealthCheck performs a comprehensive database health check
func HealthCheck(db *pgxpool.Pool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Test basic connectivity
	if err := db.Ping(ctx); err != nil {
		return fmt.Errorf("ping failed: %v", err)
	}

	// Test query execution
	var version string
	err := db.QueryRow(ctx, "SELECT version()").Scan(&version)
	if err != nil {
		return fmt.Errorf("query test failed: %v", err)
	}

	// Test transaction
	tx, err := db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("transaction begin failed: %v", err)
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, "SELECT 1")
	if err != nil {
		return fmt.Errorf("transaction query failed: %v", err)
	}

	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("transaction commit failed: %v", err)
	}

	return nil
}

// GetConnectionStats returns current connection pool statistics
func GetConnectionStats(db *pgxpool.Pool) map[string]interface{} {
	stats := db.Stat()

	return map[string]interface{}{
		"total_connections":          stats.TotalConns(),
		"acquired_connections":       stats.AcquiredConns(),
		"idle_connections":           stats.IdleConns(),
		"max_connections":            stats.MaxConns(),
		"acquire_count":              stats.AcquireCount(),
		"acquire_duration_ms":        stats.AcquireDuration().Milliseconds(),
		"canceled_acquire_count":     stats.CanceledAcquireCount(),
		"constructed_connections":    stats.ConstructingConns(),
		"empty_acquire_count":        stats.EmptyAcquireCount(),
		"max_lifetime_destroy_count": stats.MaxLifetimeDestroyCount(),
		"max_idle_destroy_count":     stats.MaxIdleDestroyCount(),
	}
}
