package main

import "net/http"

// healthcheck godoc
// @Summary      Check API readiness
// @Description  Returns service availability and runtime environment.
// @Tags         system
// @Produce      json
// @Success      200  {object}  HealthResponse
// @Failure      429  {object}  ErrorResponse  "rate limited"
// @Router       /healthcheck [get]
func (app *application) healthcheck(w http.ResponseWriter, _ *http.Request) {
	app.writeJSON(w, http.StatusOK, envelope{
		"data": HealthData{
			Status: "available",
			Env:    app.cfg.env,
		},
	}, nil)
}

// showMetrics godoc
// @Summary      Show runtime metrics
// @Description  Returns request status counts, queued/failed background jobs, open WebSocket connections, and AI token usage.
// @Tags         system
// @Produce      json
// @Success      200  {object}  MetricsResponse
// @Failure      429  {object}  ErrorResponse  "rate limited"
// @Router       /metrics [get]
func (app *application) showMetrics(w http.ResponseWriter, _ *http.Request) {
	queued, failed := app.jobs.Stats()
	snap := app.metrics.snapshot(
		queued,
		failed,
		app.hub.OpenConnections(),
		app.ai.TokensTotal(),
	)
	app.writeJSON(w, http.StatusOK, envelope{"data": snap}, nil)
}
