package main

import "net/http"

// healthcheck godoc
// @Summary      Check API and store readiness
// @Description  Returns service availability, runtime environment, and PostgreSQL/MongoDB/Neo4j store health.
// @Tags         system
// @Produce      json
// @Success      200  {object}  HealthResponse
// @Failure      429  {object}  ErrorResponse  "rate limited"
// @Router       /healthcheck [get]
func (app *application) healthcheck(w http.ResponseWriter, r *http.Request) {
	stores := map[string]string{
		"postgres": "up",
		"mongodb":  "up",
		"neo4j":    "up",
	}
	status := "available"

	if app.pgPing != nil {
		if err := app.pgPing(r.Context()); err != nil {
			stores["postgres"] = "down"
			status = "degraded"
		}
	}
	if app.events != nil {
		if err := app.events.Ping(r.Context()); err != nil {
			stores["mongodb"] = "down"
			status = "degraded"
		}
	}
	if app.graph != nil {
		if err := app.graph.Ping(r.Context()); err != nil {
			stores["neo4j"] = "down"
			status = "degraded"
		}
	}

	app.writeJSON(w, http.StatusOK, envelope{
		"data": HealthData{
			Status: status,
			Env:    app.cfg.env,
			Stores: stores,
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
