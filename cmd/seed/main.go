package main

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/tsion/addis-eats-api/internal/database"
	"github.com/tsion/addis-eats-api/internal/events"
	"github.com/tsion/addis-eats-api/internal/graph"
	"github.com/tsion/addis-eats-api/internal/menu"
	"github.com/tsion/addis-eats-api/internal/order"
	"github.com/tsion/addis-eats-api/internal/outbox"
	"github.com/tsion/addis-eats-api/internal/user"
	"golang.org/x/crypto/bcrypt"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx := context.Background()

	pgDSN := envOrDefault("POSTGRES_DSN", "postgres://addiseats:addiseats_dev@localhost:5433/addis_eats?sslmode=disable")
	mongoURI := envOrDefault("MONGO_URI", "mongodb://addiseats:addiseats_dev@localhost:27017/?authSource=admin")
	mongoDB := envOrDefault("MONGO_DB", "addis_eats")
	neo4jURI := envOrDefault("NEO4J_URI", "bolt://localhost:7687")
	neo4jUser := envOrDefault("NEO4J_USER", "neo4j")
	neo4jPass := envOrDefault("NEO4J_PASSWORD", "addiseats_dev")

	pool, err := database.OpenPostgres(ctx, pgDSN)
	if err != nil {
		logger.Error("postgres connect failed", "err", err.Error())
		os.Exit(1)
	}
	defer pool.Close()

	hash, err := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.DefaultCost)
	if err != nil {
		logger.Error("hash password failed", "err", err.Error())
		os.Exit(1)
	}
	pwHash := string(hash)

	users := []user.User{
		{ID: "u-almaz", Phone: "0911223344", Name: "Almaz Tadesse", Role: user.RoleCustomer, PasswordHash: pwHash},
		{ID: "u-bekele", Phone: "0955667788", Name: "Bekele Lemma", Role: user.RoleCustomer, PasswordHash: pwHash},
		{ID: "u-dawit", Phone: "0922334455", Name: "Dawit Mekonnen", Role: user.RoleCourier, PasswordHash: pwHash},
		{ID: "u-solomon", Phone: "0966778899", Name: "Solomon Girma", Role: user.RoleCourier, PasswordHash: pwHash},
		{ID: "u-kategna", Phone: "0933445566", Name: "Kategna Restaurant", Role: user.RoleRestaurant, PasswordHash: pwHash},
		{ID: "u-yod", Phone: "0944556677", Name: "Yod Abyssinia", Role: user.RoleRestaurant, PasswordHash: pwHash},
	}
	for _, u := range users {
		if _, err := pool.Exec(ctx, `
			INSERT INTO users (id, phone, name, role, password_hash)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (id) DO NOTHING
		`, u.ID, u.Phone, u.Name, string(u.Role), u.PasswordHash); err != nil {
			logger.Error("seed user failed", "user_id", u.ID, "err", err.Error())
			os.Exit(1)
		}
	}

	dishes := []menu.Dish{
		{ID: "d1", RestaurantID: "u-kategna", Name: "Beyaynetu Platter", PriceSantim: 32000, IsFasting: true, IsAvailable: true},
		{ID: "d2", RestaurantID: "u-kategna", Name: "Doro Wat with Injera", PriceSantim: 55000, IsFasting: false, IsAvailable: true},
		{ID: "d3", RestaurantID: "u-kategna", Name: "Shiro Tegamino", PriceSantim: 28000, IsFasting: true, IsAvailable: true},
		{ID: "d4", RestaurantID: "u-kategna", Name: "Special Kitfo", PriceSantim: 62000, IsFasting: false, IsAvailable: true},
		{ID: "d5", RestaurantID: "u-kategna", Name: "Misir Wat Combo", PriceSantim: 26000, IsFasting: true, IsAvailable: true},
		{ID: "d6", RestaurantID: "u-kategna", Name: "Derek Tibs", PriceSantim: 58000, IsFasting: false, IsAvailable: true},
		{ID: "d7", RestaurantID: "u-yod", Name: "Yod Fasting Mahberawi", PriceSantim: 35000, IsFasting: true, IsAvailable: true},
		{ID: "d8", RestaurantID: "u-yod", Name: "Shekla Tibs", PriceSantim: 65000, IsFasting: false, IsAvailable: true},
		{ID: "d9", RestaurantID: "u-yod", Name: "Gomen Besiga", PriceSantim: 48000, IsFasting: false, IsAvailable: true},
		{ID: "d10", RestaurantID: "u-yod", Name: "Azifa & Kik Alicha", PriceSantim: 24000, IsFasting: true, IsAvailable: true},
		{ID: "d11", RestaurantID: "u-yod", Name: "Awaze Tibs", PriceSantim: 59000, IsFasting: false, IsAvailable: true},
		{ID: "d12", RestaurantID: "u-yod", Name: "Fasting Firfir", PriceSantim: 25000, IsFasting: true, IsAvailable: true},
	}
	for _, d := range dishes {
		if _, err := pool.Exec(ctx, `
			INSERT INTO dishes (id, restaurant_id, name, price_santim, is_fasting, is_available, image_key, image_type, image_url)
			VALUES ($1, $2, $3, $4, $5, $6, '', '', '')
			ON CONFLICT (id) DO NOTHING
		`, d.ID, d.RestaurantID, d.Name, d.PriceSantim, d.IsFasting, d.IsAvailable); err != nil {
			logger.Error("seed dish failed", "dish_id", d.ID, "err", err.Error())
			os.Exit(1)
		}
	}

	dawit := "u-dawit"
	solomon := "u-solomon"
	now := time.Now().UTC()
	seedOrders := []order.Order{
		{
			ID: "o-seed-1", UserID: "u-almaz", RestaurantID: "u-kategna", Area: "Bole", Status: order.Pending,
			Items:          []order.OrderItem{{OrderID: "o-seed-1", DishID: "d2", DishName: "Doro Wat with Injera", Quantity: 1, UnitSantim: 55000}},
			SubtotalSantim: 55000, DeliverySantim: 5000, ServiceSantim: 2750, TotalSantim: 62750,
			CreatedAt: now.Add(-20 * time.Minute), UpdatedAt: now.Add(-20 * time.Minute),
		},
		{
			ID: "o-seed-2", UserID: "u-almaz", CourierID: &dawit, RestaurantID: "u-kategna", Area: "Kazanchis", Status: order.Preparing,
			Items:          []order.OrderItem{{OrderID: "o-seed-2", DishID: "d1", DishName: "Beyaynetu Platter", Quantity: 2, UnitSantim: 32000}},
			SubtotalSantim: 64000, DeliverySantim: 6000, ServiceSantim: 3200, TotalSantim: 73200,
			CreatedAt: now.Add(-15 * time.Minute), UpdatedAt: now.Add(-10 * time.Minute),
		},
		{
			ID: "o-seed-3", UserID: "u-almaz", CourierID: &dawit, RestaurantID: "u-yod", Area: "Piassa", Status: order.Delivered,
			Items:          []order.OrderItem{{OrderID: "o-seed-3", DishID: "d8", DishName: "Shekla Tibs", Quantity: 1, UnitSantim: 65000}},
			SubtotalSantim: 65000, DeliverySantim: 7500, ServiceSantim: 3250, TotalSantim: 75750,
			CreatedAt: now.Add(-2 * time.Hour), UpdatedAt: now.Add(-1 * time.Hour),
		},
		{
			ID: "o-seed-4", UserID: "u-bekele", CourierID: &solomon, RestaurantID: "u-yod", Area: "CMC", Status: order.OnTheWay,
			Items: []order.OrderItem{
				{OrderID: "o-seed-4", DishID: "d8", DishName: "Shekla Tibs", Quantity: 1, UnitSantim: 65000},
				{OrderID: "o-seed-4", DishID: "d7", DishName: "Yod Fasting Mahberawi", Quantity: 1, UnitSantim: 35000},
			},
			SubtotalSantim: 100000, DeliverySantim: 10000, ServiceSantim: 5000, TotalSantim: 115000,
			CreatedAt: now.Add(-30 * time.Minute), UpdatedAt: now.Add(-5 * time.Minute),
		},
	}

	pgOrders := order.NewPostgresStore(pool)
	for _, o := range seedOrders {
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM orders WHERE id = $1)`, o.ID).Scan(&exists); err != nil {
			logger.Error("check seed order failed", "order_id", o.ID, "err", err.Error())
			os.Exit(1)
		}
		if exists {
			continue
		}
		if err := pgOrders.Create(ctx, o); err != nil {
			logger.Error("seed order failed", "order_id", o.ID, "err", err.Error())
			os.Exit(1)
		}
	}

	mongoStore, err := events.NewMongoStore(ctx, mongoURI, mongoDB)
	if err != nil {
		logger.Error("mongodb connect failed", "err", err.Error())
		os.Exit(1)
	}
	defer func() { _ = mongoStore.Close(context.Background()) }()

	graphStore, err := graph.NewNeo4jStore(ctx, neo4jURI, neo4jUser, neo4jPass)
	if err != nil {
		logger.Error("neo4j connect failed", "err", err.Error())
		os.Exit(1)
	}
	defer func() { _ = graphStore.Close(context.Background()) }()

	proc := outbox.NewProcessor(outbox.NewPostgresStore(pool), mongoStore, graphStore, logger)
	drained, err := proc.DrainOnce(ctx, 100)
	if err != nil {
		logger.Error("seed outbox drain failed", "err", err.Error())
		os.Exit(1)
	}

	logger.Info("seed completed idempotently", "users", len(users), "dishes", len(dishes), "orders", len(seedOrders), "outbox_drained", drained)
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
