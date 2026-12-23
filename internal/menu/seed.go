package menu

import "context"

// Seed populates 12 representative Addis Ababa dishes from Kategna and Yod Abyssinia.
func Seed(ctx context.Context, s Store) error {
	dishes := []Dish{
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
		if err := s.Create(ctx, d); err != nil {
			return err
		}
	}
	return nil
}
