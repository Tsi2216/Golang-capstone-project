package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/tsion/addis-eats-api/internal/complaint"
	"github.com/tsion/addis-eats-api/internal/jobs"
	"github.com/tsion/addis-eats-api/internal/validator"
)

type createComplaintRequest struct {
	OrderID string `json:"order_id" example:"o-seed-1"`
	Text    string `json:"text" example:"Order arrived late and cold"`
}

func (in *createComplaintRequest) Validate(v *validator.Validator) {
	v.Check(strings.TrimSpace(in.OrderID) != "", "order_id", "must be provided")
	text := strings.TrimSpace(in.Text)
	v.Check(len(text) >= 5, "text", "must be at least 5 characters")
	v.Check(len(text) <= 1000, "text", "must not exceed 1000 characters")
}

// createComplaint godoc
// @Summary      File an order complaint
// @Description  Creates a complaint on the customer's own order and queues background AI triage. If the AI provider fails, the complaint still succeeds and degrades to uncategorised.
// @Tags         complaints
// @Accept       json
// @Produce      json
// @Security     bearerAuth
// @Param        body  body      createComplaintRequest  true  "Complaint payload"
// @Success      201   {object}  ComplaintResponse
// @Failure      400   {object}  ErrorResponse  "malformed JSON or unknown field"
// @Failure      401   {object}  ErrorResponse  "authentication required"
// @Failure      403   {object}  ErrorResponse  "customer role required"
// @Failure      404   {object}  ErrorResponse  "order not found"
// @Failure      422   {object}  ErrorResponse  "validation failed"
// @Failure      429   {object}  ErrorResponse  "rate limited"
// @Failure      500   {object}  ErrorResponse  "internal error"
// @Router       /complaints [post]
func (app *application) createComplaint(w http.ResponseWriter, r *http.Request) {
	var in createComplaintRequest
	if err := app.decodeJSON(w, r, &in); err != nil {
		app.badRequest(w, err.Error())
		return
	}

	v := validator.New()
	in.Validate(v)
	if !v.Valid() {
		app.failedValidation(w, v.Errors)
		return
	}

	o, err := app.orders.ByID(r.Context(), strings.TrimSpace(in.OrderID))
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	claims := claimsFrom(r)
	if !app.canView(claims, o) {
		app.notFound(w, "order not found")
		return
	}

	c := complaint.New(o.ID, claims.Sub, strings.TrimSpace(in.Text))
	if err := app.complaints.Create(r.Context(), c); err != nil {
		app.handleError(w, r, err)
		return
	}

	reqID := requestIDFrom(r)
	_ = app.jobs.Submit(jobs.Job{
		Name:      "ai.triage.complaint",
		Key:       fmt.Sprintf("complaint:%s", c.ID),
		RequestID: reqID,
		OrderID:   o.ID,
		Run: func(ctx context.Context) error {
			cat, err := app.ai.Triage(ctx, c.Text)
			if err != nil {
				app.logger.Warn("ai triage degraded",
					"complaint_id", c.ID,
					"request_id", reqID,
					"err", err.Error(),
				)
				_ = app.complaints.SetCategory(ctx, c.ID, "uncategorised")
				return nil
			}
			return app.complaints.SetCategory(ctx, c.ID, cat)
		},
	})

	headers := http.Header{"Location": []string{fmt.Sprintf("/v1/complaints/%s", c.ID)}}
	app.writeJSON(w, http.StatusCreated, envelope{"data": c}, headers)
}
