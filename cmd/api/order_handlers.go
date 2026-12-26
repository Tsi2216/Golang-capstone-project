package main

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/tsion/addis-eats-api/internal/events"
	"github.com/tsion/addis-eats-api/internal/jobs"
	"github.com/tsion/addis-eats-api/internal/notify"
	"github.com/tsion/addis-eats-api/internal/order"
	"github.com/tsion/addis-eats-api/internal/stream"
	"github.com/tsion/addis-eats-api/internal/user"
	"github.com/tsion/addis-eats-api/internal/validator"
)

type orderItemInput struct {
	DishID   string `json:"dish_id" example:"d2"`
	Quantity int    `json:"quantity" example:"2"`
}

type createOrderRequest struct {
	Area  string           `json:"area" example:"Bole"`
	Items []orderItemInput `json:"items"`
}

func (in *createOrderRequest) Validate(v *validator.Validator) {
	v.Check(order.IsSupportedArea(in.Area), "area", "must be one of Bole, Kazanchis, Piassa, CMC")
	v.Check(len(in.Items) > 0, "items", "must contain at least one item")
	v.Check(len(in.Items) <= 20, "items", "must not exceed 20 items")
	for i, it := range in.Items {
		if strings.TrimSpace(it.DishID) == "" {
			v.AddError("items", fmt.Sprintf("item %d dish_id must be provided", i))
			break
		}
		if it.Quantity < 1 || it.Quantity > 20 {
			v.AddError("items", fmt.Sprintf("item %d quantity must be between 1 and 20", i))
			break
		}
	}
}

// updateOrderRequest exposes ONLY status so clients cannot mass-assign totals or owners.
type updateOrderRequest struct {
	Status *string `json:"status" example:"cancelled"`
}

func (in *updateOrderRequest) Validate(v *validator.Validator) {
	v.Check(in.Status != nil && strings.TrimSpace(*in.Status) != "", "status", "must be provided")
	if in.Status != nil && strings.TrimSpace(*in.Status) != "" {
		st := order.Status(strings.TrimSpace(*in.Status))
		v.Check(order.IsValidStatus(st), "status", "must be a valid order status")
	}
}

// createOrder godoc
// @Summary      Place an order
// @Description  Creates an order for the authenticated customer. User identity comes from the JWT and total_santim is computed server-side from copied dish unit prices.
// @Tags         orders
// @Accept       json
// @Produce      json
// @Security     bearerAuth
// @Param        body  body      createOrderRequest  true  "Order request"
// @Success      201   {object}  OrderResponse
// @Failure      400   {object}  ErrorResponse  "malformed JSON or unknown field"
// @Failure      401   {object}  ErrorResponse  "authentication required"
// @Failure      403   {object}  ErrorResponse  "customer role required"
// @Failure      422   {object}  ErrorResponse  "validation failed"
// @Failure      429   {object}  ErrorResponse  "rate limited"
// @Failure      500   {object}  ErrorResponse  "internal error"
// @Router       /orders [post]
func (app *application) createOrder(w http.ResponseWriter, r *http.Request) {
	var in createOrderRequest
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

	dishIDs := make([]string, len(in.Items))
	for i, it := range in.Items {
		dishIDs[i] = it.DishID
	}
	dishMap, err := app.dishes.ByIDs(r.Context(), dishIDs)
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	var restaurantID string
	items := make([]order.OrderItem, 0, len(in.Items))
	for _, it := range in.Items {
		d, ok := dishMap[it.DishID]
		if !ok {
			v.AddError("items", fmt.Sprintf("unknown dish_id %q", it.DishID))
			app.failedValidation(w, v.Errors)
			return
		}
		if !d.IsAvailable {
			v.AddError("items", fmt.Sprintf("dish %q is currently unavailable", it.DishID))
			app.failedValidation(w, v.Errors)
			return
		}
		if restaurantID == "" {
			restaurantID = d.RestaurantID
		} else if d.RestaurantID != restaurantID {
			v.AddError("items", "all items in an order must belong to the same restaurant")
			app.failedValidation(w, v.Errors)
			return
		}
		items = append(items, order.OrderItem{
			DishID:     d.ID,
			DishName:   d.Name,
			Quantity:   it.Quantity,
			UnitSantim: d.PriceSantim,
		})
	}

	claims := claimsFrom(r)
	o, err := order.NewOrder(claims.Sub, restaurantID, in.Area, items)
	if err != nil {
		app.failedValidation(w, map[string]string{"order": err.Error()})
		return
	}

	if err := app.orders.Create(r.Context(), o); err != nil {
		app.handleError(w, r, err)
		return
	}

	// Best effort background notification: must never fail the 201 transaction.
	reqID := requestIDFrom(r)
	_ = app.jobs.Submit(jobs.Job{
		Name:      "notify.order.confirmed",
		Key:       fmt.Sprintf("order:%s:%s", o.ID, o.Status),
		RequestID: reqID,
		OrderID:   o.ID,
		Run: func(ctx context.Context) error {
			return app.notifier.SendOrderEvent(ctx, notify.Notification{
				OrderID:   o.ID,
				UserID:    o.UserID,
				Status:    string(o.Status),
				RequestID: reqID,
			})
		},
	})

	headers := http.Header{"Location": []string{fmt.Sprintf("/v1/orders/%s", o.ID)}}
	app.writeJSON(w, http.StatusCreated, envelope{"data": o}, headers)
}

// listOrders godoc
// @Summary      List orders
// @Description  Lists orders scoped strictly by the caller's JWT identity and role (customer, courier, or restaurant).
// @Tags         orders
// @Produce      json
// @Security     bearerAuth
// @Param        status  query     string   false  "Optional status filter"
// @Param        page    query     integer  false  "Page number (default 1)"
// @Param        limit   query     integer  false  "Page size (default 20, max 100)"
// @Success      200     {object}  OrderListResponse
// @Failure      401     {object}  ErrorResponse  "authentication required"
// @Failure      422     {object}  ErrorResponse  "invalid query parameter"
// @Failure      429     {object}  ErrorResponse  "rate limited"
// @Failure      500     {object}  ErrorResponse  "internal error"
// @Router       /orders [get]
func (app *application) listOrders(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	v := validator.New()

	f := order.Filter{
		Status: readOptionalStatus(qs, "status", v),
	}
	page := readInt(qs, "page", 1, v)
	limit := readInt(qs, "limit", 20, v)
	v.Check(page >= 1, "page", "must be at least 1")
	v.Check(limit >= 1, "limit", "must be at least 1")
	if !v.Valid() {
		app.failedValidation(w, v.Errors)
		return
	}
	limit = clamp(limit, 1, 100)

	claims := claimsFrom(r)
	switch claims.Role {
	case user.RoleCustomer:
		f.UserID = claims.Sub
	case user.RoleCourier:
		f.CourierID = claims.Sub
	case user.RoleRestaurant:
		f.RestaurantID = claims.Sub
	default:
		app.forbidden(w)
		return
	}

	orders, total, err := app.orders.Page(r.Context(), f, page, limit)
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	app.writeJSON(w, http.StatusOK, envelope{
		"data": orders,
		"meta": newPageMeta(page, limit, total),
	}, nil)
}

// showOrder godoc
// @Summary      Get composed order detail
// @Description  Assembles an order from PostgreSQL (source of truth), MongoDB (event timeline), and Neo4j (dish suggestions). Degrades gracefully if MongoDB or Neo4j is unavailable. Returns 404 for both missing and unowned orders.
// @Tags         orders
// @Produce      json
// @Security     bearerAuth
// @Param        id   path      string  true  "Order ID"
// @Success      200  {object}  OrderDetailResponse
// @Failure      401  {object}  ErrorResponse  "authentication required"
// @Failure      404  {object}  ErrorResponse  "order not found"
// @Failure      429  {object}  ErrorResponse  "rate limited"
// @Failure      500  {object}  ErrorResponse  "internal error"
// @Router       /orders/{id} [get]
func (app *application) showOrder(w http.ResponseWriter, r *http.Request) {
	o, err := app.orders.ByID(r.Context(), r.PathValue("id"))
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	claims := claimsFrom(r)
	if !app.canView(claims, o) {
		app.notFound(w, "order not found")
		return
	}

	var degraded []string

	timeline, err := app.events.ByOrderID(r.Context(), o.ID)
	if err != nil {
		app.logger.Warn("mongo timeline unavailable; degrading to empty timeline",
			"order_id", o.ID,
			"request_id", requestIDFrom(r),
			"err", err.Error(),
		)
		timeline = []events.OrderEvent{}
		degraded = append(degraded, "mongodb")
	}

	suggestions, err := app.graph.SuggestDishes(r.Context(), o.UserID, o.ID, 3)
	if err != nil {
		app.logger.Warn("neo4j suggestions unavailable; degrading to null suggestions",
			"order_id", o.ID,
			"request_id", requestIDFrom(r),
			"err", err.Error(),
		)
		suggestions = nil
		degraded = append(degraded, "neo4j")
	}

	detail := OrderDetail{
		Order:       o,
		Timeline:    timeline,
		Suggestions: suggestions,
		Degraded:    degraded,
	}

	app.writeJSON(w, http.StatusOK, envelope{"data": detail}, nil)
}

// updateOrder godoc
// @Summary      Transition order status
// @Description  Moves an order to a new lifecycle status if permitted by the role transition table. Returns 404 when unowned and 422 on illegal state transitions.
// @Tags         orders
// @Accept       json
// @Produce      json
// @Security     bearerAuth
// @Param        id    path      string              true  "Order ID"
// @Param        body  body      updateOrderRequest  true  "Target status"
// @Success      200   {object}  OrderResponse
// @Failure      400   {object}  ErrorResponse  "malformed JSON or unknown field"
// @Failure      401   {object}  ErrorResponse  "authentication required"
// @Failure      404   {object}  ErrorResponse  "order not found"
// @Failure      422   {object}  ErrorResponse  "illegal transition or invalid status"
// @Failure      429   {object}  ErrorResponse  "rate limited"
// @Failure      500   {object}  ErrorResponse  "internal error"
// @Router       /orders/{id} [patch]
func (app *application) updateOrder(w http.ResponseWriter, r *http.Request) {
	var in updateOrderRequest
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

	o, err := app.orders.ByID(r.Context(), r.PathValue("id"))
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	claims := claimsFrom(r)
	if !app.canModify(claims, o) {
		app.notFound(w, "order not found")
		return
	}

	next := order.Status(strings.TrimSpace(*in.Status))
	if !order.CanTransition(o.Status, next, claims.Role) {
		app.failedValidation(w, map[string]string{
			"status": fmt.Sprintf("cannot move from %s to %s", o.Status, next),
		})
		return
	}

	updated, err := app.orders.SetStatus(r.Context(), o.ID, next)
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	app.hub.Publish(updated.ID, stream.Event{
		OrderID:   updated.ID,
		Status:    string(updated.Status),
		UpdatedAt: updated.UpdatedAt,
	})

	reqID := requestIDFrom(r)
	_ = app.jobs.Submit(jobs.Job{
		Name:      fmt.Sprintf("notify.order.%s", updated.Status),
		Key:       fmt.Sprintf("order:%s:%s", updated.ID, updated.Status),
		RequestID: reqID,
		OrderID:   updated.ID,
		Run: func(ctx context.Context) error {
			return app.notifier.SendOrderEvent(ctx, notify.Notification{
				OrderID:   updated.ID,
				UserID:    updated.UserID,
				Status:    string(updated.Status),
				RequestID: reqID,
			})
		},
	})

	app.writeJSON(w, http.StatusOK, envelope{"data": updated}, nil)
}

// streamOrder godoc
// @Summary      Stream live order status
// @Description  Upgrades to a WebSocket connection pushing status transitions for an owned order. Best-effort delivery; clients reconcile via GET /v1/orders/{id}.
// @Tags         orders
// @Produce      json
// @Security     bearerAuth
// @Param        id   path      string  true  "Order ID"
// @Success      101  {string}  string  "Switching Protocols"
// @Failure      401  {object}  ErrorResponse  "authentication required"
// @Failure      404  {object}  ErrorResponse  "order not found"
// @Failure      429  {object}  ErrorResponse  "rate limited"
// @Router       /orders/{id}/stream [get]
func (app *application) streamOrder(w http.ResponseWriter, r *http.Request) {
	o, err := app.orders.ByID(r.Context(), r.PathValue("id"))
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	claims := claimsFrom(r)
	if !app.canView(claims, o) {
		app.notFound(w, "order not found")
		return
	}

	upgrader := websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 1024,
		CheckOrigin: func(r *http.Request) bool {
			origin := r.Header.Get("Origin")
			if origin == "" {
				return true // non-browser CLI/Postman clients
			}
			return slices.Contains(app.cfg.allowedOrigins, origin)
		},
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	events, cancel := app.hub.Subscribe(o.ID)
	defer cancel()

	// Send initial snapshot immediately upon connection.
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if err := conn.WriteJSON(stream.Event{
		OrderID:   o.ID,
		Status:    string(o.Status),
		UpdatedAt: o.UpdatedAt,
	}); err != nil {
		return
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	for {
		select {
		case <-done:
			return
		case <-r.Context().Done():
			return
		case ev, ok := <-events:
			if !ok {
				_ = conn.WriteControl(websocket.CloseMessage,
					websocket.FormatCloseMessage(websocket.CloseGoingAway, "server shutting down"),
					time.Now().Add(time.Second))
				return
			}
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteJSON(ev); err != nil {
				return
			}
		}
	}
}
