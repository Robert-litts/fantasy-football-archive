package main

import (
	"context"
	"net/http"
	"time"
)

const readinessCheckTimeout = 2 * time.Second

func (app *application) healthcheckHandler(w http.ResponseWriter, r *http.Request) {
	env := envelope{
		"status": "available",
		"system_info": map[string]string{
			"environment": app.config.env,
			"version":     version,
		},
	}

	err := app.writeJSON(w, http.StatusOK, env, nil)
	if err != nil {
		app.serverErrorResponse(w, r, err)
	}
}

func (app *application) readyzHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), readinessCheckTimeout)
	defer cancel()

	checks := make(map[string]string, 3)
	ready := true

	runCheck := func(name string, ping dependencyPinger, required bool) {
		if ping == nil {
			if required {
				checks[name] = "unavailable"
				ready = false
			} else {
				checks[name] = "not_configured"
			}
			return
		}
		if err := ping(ctx); err != nil {
			if app.logger != nil {
				app.logger.Warn("readiness check failed", "dependency", name, "error", err)
			}
			checks[name] = "error"
			ready = false
			return
		}
		checks[name] = "ok"
	}

	runCheck("espn_db", app.espnPing, true)
	runCheck("sleeper_db", app.sleeperPing, false)
	runCheck("redis", app.redisPing, true)

	status := "ready"
	httpStatus := http.StatusOK
	if !ready {
		status = "degraded"
		httpStatus = http.StatusServiceUnavailable
	}

	env := envelope{
		"status": status,
		"checks": checks,
	}
	if err := app.writeJSON(w, httpStatus, env, nil); err != nil {
		app.serverErrorResponse(w, r, err)
	}
}
