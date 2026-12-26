package outbox

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/tsion/addis-eats-api/internal/events"
	"github.com/tsion/addis-eats-api/internal/graph"
)

// Processor drains pending outbox rows into MongoDB (timeline) and Neo4j (graph projection).
type Processor struct {
	outbox Store
	events events.Store
	graph  graph.Store
	logger *slog.Logger
}

// NewProcessor constructs an outbox Processor.
func NewProcessor(outbox Store, events events.Store, graph graph.Store, logger *slog.Logger) *Processor {
	return &Processor{
		outbox: outbox,
		events: events,
		graph:  graph,
		logger: logger,
	}
}

type orderEventPayload struct {
	EventID        string                      `json:"event_id"`
	OrderID        string                      `json:"order_id"`
	UserID         string                      `json:"user_id"`
	RestaurantID   string                      `json:"restaurant_id"`
	CourierID      string                      `json:"courier_id"`
	Area           string                      `json:"area"`
	TotalSantim    int                         `json:"total_santim"`
	ItemCount      int                         `json:"item_count"`
	PreviousStatus string                      `json:"previous_status"`
	NextStatus     string                      `json:"next_status"`
	OccurredAt     time.Time                   `json:"occurred_at"`
	Items          []graph.OrderItemProjection `json:"items"`
}

// DrainOnce processes up to batchSize pending outbox events and returns the count drained.
func (p *Processor) DrainOnce(ctx context.Context, batchSize int) (int, error) {
	pending, err := p.outbox.Pending(ctx, batchSize)
	if err != nil {
		return 0, err
	}

	drained := 0
	for _, ev := range pending {
		var payload orderEventPayload
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			_ = p.outbox.MarkFailed(ctx, ev.ID, err.Error())
			p.logger.Error("outbox payload decode failed", "outbox_id", ev.ID, "err", err.Error())
			continue
		}

		occurred := payload.OccurredAt
		if occurred.IsZero() {
			occurred = ev.CreatedAt
		}
		eventID := payload.EventID
		if eventID == "" {
			eventID = ev.EventID
		}

		doc := events.OrderEvent{
			EventID:        eventID,
			OrderID:        payload.OrderID,
			EventType:      ev.EventType,
			OccurredAt:     occurred,
			Area:           payload.Area,
			TotalSantim:    payload.TotalSantim,
			ItemCount:      payload.ItemCount,
			CourierID:      payload.CourierID,
			PreviousStatus: payload.PreviousStatus,
			NextStatus:     payload.NextStatus,
		}
		if err := p.events.Record(ctx, doc); err != nil {
			_ = p.outbox.MarkFailed(ctx, ev.ID, err.Error())
			p.logger.Warn("outbox mongo sync failed", "outbox_id", ev.ID, "order_id", payload.OrderID, "err", err.Error())
			continue
		}

		if ev.EventType == "order.created" && len(payload.Items) > 0 && p.graph != nil {
			proj := graph.OrderProjection{
				OrderID:      payload.OrderID,
				CustomerID:   payload.UserID,
				RestaurantID: payload.RestaurantID,
				Items:        payload.Items,
			}
			if err := p.graph.ProjectOrder(ctx, proj); err != nil {
				_ = p.outbox.MarkFailed(ctx, ev.ID, err.Error())
				p.logger.Warn("outbox neo4j sync failed", "outbox_id", ev.ID, "order_id", payload.OrderID, "err", err.Error())
				continue
			}
		}

		if err := p.outbox.MarkProcessed(ctx, ev.ID); err != nil {
			return drained, err
		}
		drained++
		p.logger.Info("outbox event drained",
			"outbox_id", ev.ID,
			"event_id", eventID,
			"event_type", ev.EventType,
			"order_id", payload.OrderID,
		)
	}
	return drained, nil
}
