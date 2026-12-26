package polyglot_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/tsion/addis-eats-api/internal/database"
	"github.com/tsion/addis-eats-api/internal/events"
	"github.com/tsion/addis-eats-api/internal/graph"
	"github.com/tsion/addis-eats-api/internal/order"
	"github.com/tsion/addis-eats-api/internal/outbox"
)

func randomSuffix() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func TestPolyglotStoresOutboxRollbackAndDrain(t *testing.T) {
	pgDSN := os.Getenv("POSTGRES_DSN")
	mongoURI := os.Getenv("MONGO_URI")
	neo4jURI := os.Getenv("NEO4J_URI")
	if pgDSN == "" || mongoURI == "" || neo4jURI == "" {
		t.Skip("set POSTGRES_DSN, MONGO_URI, and NEO4J_URI to run container integration tests")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := database.OpenPostgres(ctx, pgDSN)
	if err != nil {
		t.Fatalf("OpenPostgres: %v", err)
	}
	defer pool.Close()

	mongoDB := os.Getenv("MONGO_DB")
	if mongoDB == "" {
		mongoDB = "addis_eats"
	}
	mongoStore, err := events.NewMongoStore(ctx, mongoURI, mongoDB)
	if err != nil {
		t.Fatalf("NewMongoStore: %v", err)
	}
	defer func() { _ = mongoStore.Close(context.Background()) }()

	neo4jUser := os.Getenv("NEO4J_USER")
	if neo4jUser == "" {
		neo4jUser = "neo4j"
	}
	neo4jPass := os.Getenv("NEO4J_PASSWORD")
	if neo4jPass == "" {
		neo4jPass = "addiseats_dev"
	}
	graphStore, err := graph.NewNeo4jStore(ctx, neo4jURI, neo4jUser, neo4jPass)
	if err != nil {
		t.Fatalf("NewNeo4jStore: %v", err)
	}
	defer func() { _ = graphStore.Close(context.Background()) }()

	pgOrders := order.NewPostgresStore(pool)
	obStore := outbox.NewPostgresStore(pool)
	proc := outbox.NewProcessor(obStore, mongoStore, graphStore, slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	// 1. Atomic rollback test: 3rd order line violates CHECK (quantity = 99 > 20).
	rollbackID := "o-rb-" + randomSuffix()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO orders (id, user_id, restaurant_id, area, status, subtotal_santim, delivery_santim, service_santim, total_santim)
		VALUES ($1, 'u-almaz', 'u-kategna', 'Bole', 'pending', 90000, 5000, 4500, 99500)
	`, rollbackID)
	if err != nil {
		_ = tx.Rollback(ctx)
		t.Fatalf("insert header: %v", err)
	}
	// Line 1 & 2 succeed; Line 3 violates chk_order_items_qty_range.
	_, err = tx.Exec(ctx, `INSERT INTO order_items (order_id, dish_id, dish_name, quantity, unit_santim) VALUES ($1, 'd1', 'Beyaynetu Platter', 1, 32000)`, rollbackID)
	if err != nil {
		t.Fatalf("line 1: %v", err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO order_items (order_id, dish_id, dish_name, quantity, unit_santim) VALUES ($1, 'd2', 'Doro Wat with Injera', 1, 55000)`, rollbackID)
	if err != nil {
		t.Fatalf("line 2: %v", err)
	}
	_, line3Err := tx.Exec(ctx, `INSERT INTO order_items (order_id, dish_id, dish_name, quantity, unit_santim) VALUES ($1, 'd3', 'Shiro Tegamino', 99, 28000)`, rollbackID)
	if line3Err == nil {
		_ = tx.Rollback(ctx)
		t.Fatal("expected CHECK constraint violation on line 3 quantity=99")
	}
	_ = tx.Rollback(ctx)

	var orderCount, lineCount int
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM orders WHERE id = $1`, rollbackID).Scan(&orderCount)
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM order_items WHERE order_id = $1`, rollbackID).Scan(&lineCount)
	if orderCount != 0 || lineCount != 0 {
		t.Fatalf("rollback failed: orderCount=%d lineCount=%d", orderCount, lineCount)
	}

	// 2. Consistency window & outbox drain test across all 3 stores.
	o, err := order.NewOrder("u-almaz", "u-yod", "Bole", []order.OrderItem{
		{DishID: "d8", DishName: "Shekla Tibs", Quantity: 1, UnitSantim: 65000},
	})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := pgOrders.Create(ctx, o); err != nil {
		t.Fatalf("pgOrders.Create: %v", err)
	}

	// Before draining, order exists in Postgres, but timeline event does not yet exist in MongoDB.
	preEvents, err := mongoStore.ByOrderID(ctx, o.ID)
	if err != nil {
		t.Fatalf("mongo pre-check: %v", err)
	}
	if len(preEvents) != 0 {
		t.Fatalf("expected 0 mongo events before drain, got %d", len(preEvents))
	}

	// Drain outbox -> MongoDB & Neo4j receive the order.created projection.
	if _, err := proc.DrainOnce(ctx, 100); err != nil {
		t.Fatalf("DrainOnce: %v", err)
	}

	postEvents, err := mongoStore.ByOrderID(ctx, o.ID)
	if err != nil || len(postEvents) != 1 || postEvents[0].EventType != "order.created" {
		t.Fatalf("expected 1 order.created event in MongoDB after drain, got %+v (err=%v)", postEvents, err)
	}

	// Transition status -> writes second outbox row -> drain -> 2 distinct event shapes in MongoDB.
	if _, err := pgOrders.SetStatus(ctx, o.ID, order.Accepted); err != nil {
		t.Fatalf("SetStatus: %v", err)
	}
	if _, err := proc.DrainOnce(ctx, 100); err != nil {
		t.Fatalf("DrainOnce 2: %v", err)
	}
	timeline, err := mongoStore.ByOrderID(ctx, o.ID)
	if err != nil || len(timeline) != 2 || timeline[1].PreviousStatus != "pending" || timeline[1].NextStatus != "accepted" {
		t.Fatalf("expected 2 timeline events in MongoDB, got %+v (err=%v)", timeline, err)
	}

	// Neo4j co-order suggestions (Bekele's seeded o-seed-4 contains d8 + d7; this order has d8 -> suggests d7).
	suggestions, err := graphStore.SuggestDishes(ctx, "u-almaz", o.ID, 3)
	if err != nil {
		t.Fatalf("SuggestDishes: %v", err)
	}
	if len(suggestions) == 0 {
		t.Fatalf("expected at least 1 Neo4j dish suggestion for co-ordered dish d8")
	}
}
