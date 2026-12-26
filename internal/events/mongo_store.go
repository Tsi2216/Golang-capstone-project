package events

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// OrderEvent represents an append-only timeline entry in MongoDB.
// Five event types share 4 core fields (event_id, order_id, event_type, occurred_at)
// and vary in event-specific fields (area, total_santim, item_count, courier_id,
// previous_status, next_status, actor_role, reason).
type OrderEvent struct {
	EventID        string    `bson:"event_id" json:"event_id"`
	OrderID        string    `bson:"order_id" json:"order_id"`
	EventType      string    `bson:"event_type" json:"event_type"`
	OccurredAt     time.Time `bson:"occurred_at" json:"occurred_at"`
	Area           string    `bson:"area,omitempty" json:"area,omitempty"`
	TotalSantim    int       `bson:"total_santim,omitempty" json:"total_santim,omitempty"`
	ItemCount      int       `bson:"item_count,omitempty" json:"item_count,omitempty"`
	CourierID      string    `bson:"courier_id,omitempty" json:"courier_id,omitempty"`
	PreviousStatus string    `bson:"previous_status,omitempty" json:"previous_status,omitempty"`
	NextStatus     string    `bson:"next_status,omitempty" json:"next_status,omitempty"`
	ActorRole      string    `bson:"actor_role,omitempty" json:"actor_role,omitempty"`
	Reason         string    `bson:"reason,omitempty" json:"reason,omitempty"`
}

// Store persists and queries order lifecycle timeline events.
type Store interface {
	EnsureSchema(ctx context.Context) error
	Record(ctx context.Context, ev OrderEvent) error
	ByOrderID(ctx context.Context, orderID string) ([]OrderEvent, error)
	Ping(ctx context.Context) error
}

// MongoStore stores order_events documents in MongoDB with JSON Schema validation
// and an ESR compound index {order_id: 1, occurred_at: 1}.
type MongoStore struct {
	client *mongo.Client
	db     *mongo.Database
	coll   *mongo.Collection
}

// NewMongoStore connects to MongoDB and verifies connectivity with Ping.
func NewMongoStore(ctx context.Context, uri, dbName string) (*MongoStore, error) {
	store, err := DialMongo(ctx, uri, dbName)
	if err != nil {
		return nil, err
	}
	if err := store.Ping(ctx); err != nil {
		_ = store.Close(context.Background())
		return nil, err
	}
	return store, nil
}

// DialMongo creates a MongoStore client pool without requiring MongoDB to be reachable at startup.
func DialMongo(ctx context.Context, uri, dbName string) (*MongoStore, error) {
	opts := options.Client().
		ApplyURI(uri).
		SetConnectTimeout(2 * time.Second).
		SetServerSelectionTimeout(2 * time.Second)
	client, err := mongo.Connect(ctx, opts)
	if err != nil {
		return nil, err
	}
	db := client.Database(dbName)
	return &MongoStore{
		client: client,
		db:     db,
		coll:   db.Collection("order_events"),
	}, nil
}

// Close disconnects the underlying MongoDB client.
func (s *MongoStore) Close(ctx context.Context) error {
	return s.client.Disconnect(ctx)
}

// Ping checks whether the MongoDB container is reachable.
func (s *MongoStore) Ping(ctx context.Context) error {
	c, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return s.client.Ping(c, nil)
}

// EnsureSchema creates the collection validator and ESR/unique indexes idempotently.
func (s *MongoStore) EnsureSchema(ctx context.Context) error {
	validator := bson.M{
		"$jsonSchema": bson.M{
			"bsonType": "object",
			"required": []string{"event_id", "order_id", "event_type", "occurred_at"},
			"properties": bson.M{
				"event_id":    bson.M{"bsonType": "string", "minLength": 1},
				"order_id":    bson.M{"bsonType": "string", "minLength": 1},
				"event_type":  bson.M{"bsonType": "string", "minLength": 1},
				"occurred_at": bson.M{"bsonType": "date"},
			},
		},
	}

	err := s.db.CreateCollection(ctx, "order_events", options.CreateCollection().SetValidator(validator))
	if err != nil {
		var cmdErr mongo.CommandError
		if !errors.As(err, &cmdErr) || cmdErr.Code != 48 { // 48 = NamespaceExists
			return err
		}
		_ = s.db.RunCommand(ctx, bson.D{
			{Key: "collMod", Value: "order_events"},
			{Key: "validator", Value: validator},
		})
	}

	indexes := []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "event_id", Value: 1}},
			Options: options.Index().SetUnique(true).SetName("idx_event_id_unique"),
		},
		{
			// ESR index: Equality on order_id, Sort on occurred_at.
			Keys:    bson.D{{Key: "order_id", Value: 1}, {Key: "occurred_at", Value: 1}},
			Options: options.Index().SetName("idx_order_timeline_esr"),
		},
	}
	_, err = s.coll.Indexes().CreateMany(ctx, indexes)
	return err
}

// Record inserts ev idempotently keyed by event_id.
func (s *MongoStore) Record(ctx context.Context, ev OrderEvent) error {
	c, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, err := s.coll.UpdateOne(
		c,
		bson.M{"event_id": ev.EventID},
		bson.M{"$setOnInsert": ev},
		options.Update().SetUpsert(true),
	)
	return err
}

// ByOrderID returns chronological timeline events for orderID.
func (s *MongoStore) ByOrderID(ctx context.Context, orderID string) ([]OrderEvent, error) {
	c, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cur, err := s.coll.Find(
		c,
		bson.M{"order_id": orderID},
		options.Find().SetSort(bson.D{{Key: "occurred_at", Value: 1}}),
	)
	if err != nil {
		return nil, err
	}
	defer cur.Close(c)

	out := make([]OrderEvent, 0)
	if err := cur.All(c, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// MemoryStore provides an in-memory event store for isolated unit tests.
type MemoryStore struct {
	mu     sync.RWMutex
	events map[string]OrderEvent
}

// NewMemoryStore creates an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{events: make(map[string]OrderEvent)}
}

func (m *MemoryStore) EnsureSchema(context.Context) error { return nil }
func (m *MemoryStore) Ping(context.Context) error         { return nil }

func (m *MemoryStore) Record(_ context.Context, ev OrderEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.events[ev.EventID]; !exists {
		m.events[ev.EventID] = ev
	}
	return nil
}

func (m *MemoryStore) ByOrderID(_ context.Context, orderID string) ([]OrderEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]OrderEvent, 0)
	for _, ev := range m.events {
		if ev.OrderID == orderID {
			out = append(out, ev)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].OccurredAt.Before(out[j].OccurredAt)
	})
	return out, nil
}
