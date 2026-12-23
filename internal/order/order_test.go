package order

import (
	"errors"
	"testing"
)

func TestComputeFees(t *testing.T) {
	cases := []struct {
		name         string
		subtotal     int
		area         string
		wantDelivery int
		wantService  int
		wantTotal    int
		wantOK       bool
	}{
		{
			name:         "Bole standard fee",
			subtotal:     55000,
			area:         "Bole",
			wantDelivery: 5000,
			wantService:  2750,
			wantTotal:    62750,
			wantOK:       true,
		},
		{
			name:         "Kazanchis standard fee",
			subtotal:     64000,
			area:         "Kazanchis",
			wantDelivery: 6000,
			wantService:  3200,
			wantTotal:    73200,
			wantOK:       true,
		},
		{
			name:         "Piassa standard fee",
			subtotal:     65000,
			area:         "Piassa",
			wantDelivery: 7500,
			wantService:  3250,
			wantTotal:    75750,
			wantOK:       true,
		},
		{
			name:         "CMC standard fee",
			subtotal:     35000,
			area:         "CMC",
			wantDelivery: 10000,
			wantService:  1750,
			wantTotal:    46750,
			wantOK:       true,
		},
		{
			name:         "Free delivery at threshold",
			subtotal:     150000,
			area:         "CMC",
			wantDelivery: 0,
			wantService:  7500,
			wantTotal:    157500,
			wantOK:       true,
		},
		{
			name:         "Service fee truncates rather than rounds",
			subtotal:     25999,
			area:         "Bole",
			wantDelivery: 5000,
			wantService:  1299, // 25999 * 5 = 129995 / 100 = 1299 (not 1300)
			wantTotal:    32298,
			wantOK:       true,
		},
		{
			name:   "Unknown area rejected",
			subtotal: 10000,
			area:   "Unknown",
			wantOK: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, s, tot, ok := ComputeFees(tc.subtotal, tc.area)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if !ok {
				return
			}
			if d != tc.wantDelivery || s != tc.wantService || tot != tc.wantTotal {
				t.Fatalf("got (%d, %d, %d), want (%d, %d, %d)", d, s, tot, tc.wantDelivery, tc.wantService, tc.wantTotal)
			}
		})
	}
}

func TestNewOrderValidation(t *testing.T) {
	cases := []struct {
		name    string
		area    string
		items   []OrderItem
		wantErr error
	}{
		{
			name:    "empty items",
			area:    "Bole",
			items:   nil,
			wantErr: ErrInvalidItems,
		},
		{
			name: "zero quantity",
			area: "Bole",
			items: []OrderItem{
				{DishID: "d1", DishName: "Beyaynetu", Quantity: 0, UnitSantim: 32000},
			},
			wantErr: ErrInvalidItems,
		},
		{
			name: "quantity over 20",
			area: "Bole",
			items: []OrderItem{
				{DishID: "d1", DishName: "Beyaynetu", Quantity: 21, UnitSantim: 32000},
			},
			wantErr: ErrInvalidItems,
		},
		{
			name: "negative unit price",
			area: "Bole",
			items: []OrderItem{
				{DishID: "d1", DishName: "Beyaynetu", Quantity: 1, UnitSantim: -100},
			},
			wantErr: ErrInvalidItems,
		},
		{
			name: "unsupported area",
			area: "Kirkos",
			items: []OrderItem{
				{DishID: "d1", DishName: "Beyaynetu", Quantity: 1, UnitSantim: 32000},
			},
			wantErr: ErrInvalidArea,
		},
		{
			name: "valid order",
			area: "Bole",
			items: []OrderItem{
				{DishID: "d1", DishName: "Beyaynetu", Quantity: 2, UnitSantim: 32000},
			},
			wantErr: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o, err := NewOrder("u-almaz", "u-kategna", tc.area, tc.items)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil {
				if o.Status != Pending {
					t.Fatalf("status = %s, want pending", o.Status)
				}
				if o.TotalSantim != o.SubtotalSantim+o.DeliverySantim+o.ServiceSantim {
					t.Fatalf("total invariant broken: %+v", o)
				}
			}
		})
	}
}
