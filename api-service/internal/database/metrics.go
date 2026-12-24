package database

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// RegisterMetrics exports connection pool usage. Call it once per process.
func RegisterMetrics(db *pgxpool.Pool) {
	for state, value := range map[string]func(*pgxpool.Stat) int32{
		"in_use": (*pgxpool.Stat).AcquiredConns,
		"idle":   (*pgxpool.Stat).IdleConns,
	} {
		promauto.NewGaugeFunc(prometheus.GaugeOpts{
			Name:        "db_pool_connections",
			Help:        "Open database connections by state.",
			ConstLabels: prometheus.Labels{"state": state},
		}, func() float64 { return float64(value(db.Stat())) })
	}
	promauto.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "db_pool_max_connections",
		Help: "Largest number of database connections allowed.",
	}, func() float64 { return float64(db.Stat().MaxConns()) })
}
