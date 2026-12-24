// File: internal/handlers/handlers.go
package handlers

import (
	"time"

	"azlo-goboiler/internal/config"
	"azlo-goboiler/internal/core"
)

type Handlers struct {
	app     *config.Application
	service core.UserService
	access  core.AccessStore
}

func New(app *config.Application, service core.UserService, access core.AccessStore) *Handlers {
	return &Handlers{
		app:     app,
		service: service,
		access:  access,
	}
}

var startTime = time.Now()
