package main

import (
	"github.com/tsion/addis-eats-api/internal/auth"
	"github.com/tsion/addis-eats-api/internal/complaint"
	"github.com/tsion/addis-eats-api/internal/events"
	"github.com/tsion/addis-eats-api/internal/graph"
	"github.com/tsion/addis-eats-api/internal/menu"
	"github.com/tsion/addis-eats-api/internal/order"
)

// Documentation-only wrapper models used by swaggo/swag to generate accurate
// envelope schemas for Swagger UI.

type HealthData struct {
	Status string            `json:"status" example:"available"`
	Env    string            `json:"env" example:"development"`
	Stores map[string]string `json:"stores"`
}

type HealthResponse struct {
	Data HealthData `json:"data"`
}

type MetricsResponse struct {
	Data metricsSnapshot `json:"data"`
}

type TokenPairResponse struct {
	Data auth.TokenPair `json:"data"`
}

type DishResponse struct {
	Data menu.Dish `json:"data"`
}

type DishListResponse struct {
	Data []menu.Dish `json:"data"`
	Meta pageMeta    `json:"meta"`
}

type OrderResponse struct {
	Data order.Order `json:"data"`
}

type OrderDetail struct {
	order.Order
	Timeline    []events.OrderEvent    `json:"timeline"`
	Suggestions []graph.DishSuggestion `json:"suggestions"`
	Degraded    []string               `json:"degraded,omitempty"`
}

type OrderDetailResponse struct {
	Data OrderDetail `json:"data"`
}

type OrderListResponse struct {
	Data []order.Order `json:"data"`
	Meta pageMeta      `json:"meta"`
}

type ComplaintResponse struct {
	Data complaint.Complaint `json:"data"`
}

type ErrorResponse struct {
	Error struct {
		Message string            `json:"message" example:"validation failed"`
		Fields  map[string]string `json:"fields,omitempty"`
	} `json:"error"`
}
