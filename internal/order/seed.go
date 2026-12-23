package order

import (
	"context"
	"time"
)

// Seed populates representative orders across roles and lifecycle states so
// GET /v1/orders returns distinct totals per role out of the box.
func Seed(ctx context.Context, s Store) error {
	dawit := "u-dawit"
	solomon := "u-solomon"
	now := time.Now().UTC()

	orders := []Order{
		{
			ID:           "o-seed-1",
			UserID:       "u-almaz",
			RestaurantID: "u-kategna",
			Area:         "Bole",
			Status:       Pending,
			Items: []OrderItem{
				{OrderID: "o-seed-1", DishID: "d2", DishName: "Doro Wat with Injera", Quantity: 1, UnitSantim: 55000},
			},
			SubtotalSantim: 55000,
			DeliverySantim: 5000,
			ServiceSantim:  2750,
			TotalSantim:    62750,
			CreatedAt:      now.Add(-20 * time.Minute),
			UpdatedAt:      now.Add(-20 * time.Minute),
		},
		{
			ID:           "o-seed-2",
			UserID:       "u-almaz",
			CourierID:    &dawit,
			RestaurantID: "u-kategna",
			Area:         "Kazanchis",
			Status:       Preparing,
			Items: []OrderItem{
				{OrderID: "o-seed-2", DishID: "d1", DishName: "Beyaynetu Platter", Quantity: 2, UnitSantim: 32000},
			},
			SubtotalSantim: 64000,
			DeliverySantim: 6000,
			ServiceSantim:  3200,
			TotalSantim:    73200,
			CreatedAt:      now.Add(-15 * time.Minute),
			UpdatedAt:      now.Add(-10 * time.Minute),
		},
		{
			ID:           "o-seed-3",
			UserID:       "u-almaz",
			CourierID:    &dawit,
			RestaurantID: "u-yod",
			Area:         "Piassa",
			Status:       Delivered,
			Items: []OrderItem{
				{OrderID: "o-seed-3", DishID: "d8", DishName: "Shekla Tibs", Quantity: 1, UnitSantim: 65000},
			},
			SubtotalSantim: 65000,
			DeliverySantim: 7500,
			ServiceSantim:  3250,
			TotalSantim:    75750,
			CreatedAt:      now.Add(-2 * time.Hour),
			UpdatedAt:      now.Add(-1 * time.Hour),
		},
		{
			ID:           "o-seed-4",
			UserID:       "u-bekele",
			CourierID:    &solomon,
			RestaurantID: "u-yod",
			Area:         "CMC",
			Status:       OnTheWay,
			Items: []OrderItem{
				{OrderID: "o-seed-4", DishID: "d7", DishName: "Yod Fasting Mahberawi", Quantity: 1, UnitSantim: 35000},
			},
			SubtotalSantim: 35000,
			DeliverySantim: 10000,
			ServiceSantim:  1750,
			TotalSantim:    46750,
			CreatedAt:      now.Add(-30 * time.Minute),
			UpdatedAt:      now.Add(-5 * time.Minute),
		},
	}

	for _, o := range orders {
		if err := s.Create(ctx, o); err != nil {
			return err
		}
	}
	return nil
}
