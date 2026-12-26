package graph

import (
	"context"
	"sync"
	"time"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
)

// DishSuggestion represents a recommended dish derived from co-ordering traversal.
type DishSuggestion struct {
	DishID       string `json:"dish_id"`
	Name         string `json:"name"`
	RestaurantID string `json:"restaurant_id"`
	Score        int64  `json:"score"`
}

// OrderItemProjection describes a single dish line in an order graph projection.
type OrderItemProjection struct {
	DishID   string `json:"dish_id"`
	DishName string `json:"dish_name"`
	Quantity int    `json:"quantity"`
}

// OrderProjection carries the fields projected into Neo4j from an outbox event.
type OrderProjection struct {
	OrderID      string                `json:"order_id"`
	CustomerID   string                `json:"user_id"`
	RestaurantID string                `json:"restaurant_id"`
	Items        []OrderItemProjection `json:"items"`
}

// Store projects order relationships and computes dish suggestions.
type Store interface {
	EnsureConstraints(ctx context.Context) error
	ProjectOrder(ctx context.Context, p OrderProjection) error
	SuggestDishes(ctx context.Context, customerID, orderID string, limit int) ([]DishSuggestion, error)
	Ping(ctx context.Context) error
}

// Neo4jStore implements Store against a Neo4j Bolt endpoint.
type Neo4jStore struct {
	driver neo4j.DriverWithContext
}

// NewNeo4jStore connects to Neo4j and verifies connectivity.
func NewNeo4jStore(ctx context.Context, uri, user, password string) (*Neo4jStore, error) {
	store, err := DialNeo4j(uri, user, password)
	if err != nil {
		return nil, err
	}
	if err := store.Ping(ctx); err != nil {
		_ = store.Close(context.Background())
		return nil, err
	}
	return store, nil
}

// DialNeo4j creates a Neo4j driver pool without requiring Neo4j to be reachable at startup.
func DialNeo4j(uri, user, password string) (*Neo4jStore, error) {
	driver, err := neo4j.NewDriverWithContext(
		uri,
		neo4j.BasicAuth(user, password, ""),
		func(c *neo4j.Config) {
			c.SocketConnectTimeout = 2 * time.Second
		},
	)
	if err != nil {
		return nil, err
	}
	return &Neo4jStore{driver: driver}, nil
}

// Close closes the Neo4j driver pool.
func (s *Neo4jStore) Close(ctx context.Context) error {
	return s.driver.Close(ctx)
}

// Ping verifies Neo4j connectivity.
func (s *Neo4jStore) Ping(ctx context.Context) error {
	c, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return s.driver.VerifyConnectivity(c)
}

// EnsureConstraints creates uniqueness constraints idempotently.
func (s *Neo4jStore) EnsureConstraints(ctx context.Context) error {
	session := s.driver.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeWrite})
	defer session.Close(ctx)

	stmts := []string{
		"CREATE CONSTRAINT customer_id IF NOT EXISTS FOR (c:Customer) REQUIRE c.id IS UNIQUE",
		"CREATE CONSTRAINT restaurant_id IF NOT EXISTS FOR (r:Restaurant) REQUIRE r.id IS UNIQUE",
		"CREATE CONSTRAINT dish_id IF NOT EXISTS FOR (d:Dish) REQUIRE d.id IS UNIQUE",
		"CREATE CONSTRAINT order_id IF NOT EXISTS FOR (o:Order) REQUIRE o.id IS UNIQUE",
	}
	for _, stmt := range stmts {
		if _, err := session.Run(ctx, stmt, nil); err != nil {
			return err
		}
	}
	return nil
}

// ProjectOrder executes an idempotent MERGE graph projection for an order and its items.
func (s *Neo4jStore) ProjectOrder(ctx context.Context, p OrderProjection) error {
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	session := s.driver.NewSession(c, neo4j.SessionConfig{AccessMode: neo4j.AccessModeWrite})
	defer session.Close(c)

	itemsParam := make([]map[string]any, len(p.Items))
	for i, it := range p.Items {
		itemsParam[i] = map[string]any{
			"dish_id":   it.DishID,
			"dish_name": it.DishName,
			"quantity":  it.Quantity,
		}
	}

	_, err := session.ExecuteWrite(c, func(tx neo4j.ManagedTransaction) (any, error) {
		_, err := tx.Run(c, `
			MERGE (cust:Customer {id: $customer_id})
			MERGE (rest:Restaurant {id: $restaurant_id})
			MERGE (ord:Order {id: $order_id})
			MERGE (cust)-[:PLACED]->(ord)
			WITH cust, rest, ord
			UNWIND $items AS item
			MERGE (d:Dish {id: item.dish_id})
			SET d.name = item.dish_name, d.restaurant_id = $restaurant_id
			MERGE (rest)-[:SERVES]->(d)
			MERGE (ord)-[rel:CONTAINS]->(d)
			SET rel.quantity = item.quantity
			MERGE (cust)-[:ORDERED]->(d)
		`, map[string]any{
			"customer_id":   p.CustomerID,
			"restaurant_id": p.RestaurantID,
			"order_id":      p.OrderID,
			"items":         itemsParam,
		})
		return nil, err
	})
	return err
}

// SuggestDishes returns co-ordered dish suggestions for customerID excluding dishes in orderID.
func (s *Neo4jStore) SuggestDishes(ctx context.Context, customerID, orderID string, limit int) ([]DishSuggestion, error) {
	if limit <= 0 {
		limit = 3
	}
	c, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	session := s.driver.NewSession(c, neo4j.SessionConfig{AccessMode: neo4j.AccessModeRead})
	defer session.Close(c)

	res, err := session.ExecuteRead(c, func(tx neo4j.ManagedTransaction) (any, error) {
		cursor, err := tx.Run(c, `
			MATCH (o:Order {id: $order_id})-[:CONTAINS]->(cur:Dish)
			WITH collect(cur) AS currentDishes
			MATCH (other:Customer)-[:ORDERED]->(shared:Dish)
			WHERE shared IN currentDishes AND other.id <> $customer_id
			MATCH (other)-[:ORDERED]->(rec:Dish)
			WHERE NOT rec IN currentDishes
			RETURN rec.id AS dish_id, rec.name AS name, rec.restaurant_id AS restaurant_id, count(DISTINCT other) AS score
			ORDER BY score DESC, dish_id ASC
			LIMIT $limit
		`, map[string]any{
			"customer_id": customerID,
			"order_id":    orderID,
			"limit":       limit,
		})
		if err != nil {
			return nil, err
		}

		suggestions := make([]DishSuggestion, 0)
		for cursor.Next(c) {
			rec := cursor.Record()
			did, _ := rec.Get("dish_id")
			name, _ := rec.Get("name")
			rid, _ := rec.Get("restaurant_id")
			score, _ := rec.Get("score")
			sID, _ := did.(string)
			sName, _ := name.(string)
			sRID, _ := rid.(string)
			sScore, _ := score.(int64)
			suggestions = append(suggestions, DishSuggestion{
				DishID:       sID,
				Name:         sName,
				RestaurantID: sRID,
				Score:        sScore,
			})
		}
		if err := cursor.Err(); err != nil {
			return nil, err
		}
		return suggestions, nil
	})
	if err != nil {
		return nil, err
	}
	return res.([]DishSuggestion), nil
}

// MemoryStore provides a lightweight in-memory graph store for unit tests.
type MemoryStore struct {
	mu     sync.RWMutex
	orders map[string]OrderProjection
}

// NewMemoryStore creates an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{orders: make(map[string]OrderProjection)}
}

func (m *MemoryStore) EnsureConstraints(context.Context) error { return nil }
func (m *MemoryStore) Ping(context.Context) error              { return nil }

func (m *MemoryStore) ProjectOrder(_ context.Context, p OrderProjection) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.orders[p.OrderID] = p
	return nil
}

func (m *MemoryStore) SuggestDishes(_ context.Context, _, orderID string, limit int) ([]DishSuggestion, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cur, ok := m.orders[orderID]
	if !ok {
		return []DishSuggestion{}, nil
	}
	inOrder := make(map[string]bool)
	for _, it := range cur.Items {
		inOrder[it.DishID] = true
	}
	counts := make(map[string]DishSuggestion)
	for _, o := range m.orders {
		if o.OrderID == orderID {
			continue
		}
		for _, it := range o.Items {
			if inOrder[it.DishID] {
				continue
			}
			s := counts[it.DishID]
			s.DishID = it.DishID
			s.Name = it.DishName
			s.RestaurantID = o.RestaurantID
			s.Score++
			counts[it.DishID] = s
		}
	}
	out := make([]DishSuggestion, 0, len(counts))
	for _, s := range counts {
		out = append(out, s)
		if len(out) >= limit && limit > 0 {
			break
		}
	}
	return out, nil
}
