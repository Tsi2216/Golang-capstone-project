package main

import (
	"net/http"

	httpSwagger "github.com/swaggo/http-swagger"
	_ "github.com/tsion/addis-eats-api/docs"
	"github.com/tsion/addis-eats-api/internal/user"
)

func (app *application) routes() http.Handler {
	mux := http.NewServeMux()

	// public
	mux.HandleFunc("GET /v1/healthcheck", app.healthcheck)
	mux.HandleFunc("GET /v1/metrics", app.showMetrics)
	mux.Handle("POST /v1/auth/login", app.rateLimitLogin(app.login))
	mux.HandleFunc("POST /v1/auth/refresh", app.refresh)
	mux.HandleFunc("GET /v1/dishes", app.listDishes)
	mux.HandleFunc("GET /v1/dishes/{id}", app.showDish)
	mux.HandleFunc("GET /v1/dishes/{id}/image", app.showDishImage)

	// authenticated, any role
	mux.Handle("GET /v1/orders", app.requireAuth(http.HandlerFunc(app.listOrders)))
	mux.Handle("GET /v1/orders/{id}", app.requireAuth(http.HandlerFunc(app.showOrder)))
	mux.Handle("PATCH /v1/orders/{id}", app.requireAuth(http.HandlerFunc(app.updateOrder)))
	mux.Handle("GET /v1/orders/{id}/stream", app.requireAuth(http.HandlerFunc(app.streamOrder)))

	// role-restricted
	mux.Handle("POST /v1/orders", app.requireRole(app.createOrder, user.RoleCustomer))
	mux.Handle("POST /v1/complaints", app.requireRole(app.createComplaint, user.RoleCustomer))
	mux.Handle("POST /v1/dishes", app.requireRole(app.createDish, user.RoleRestaurant))
	mux.Handle("PATCH /v1/dishes/{id}", app.requireRole(app.updateDish, user.RoleRestaurant))
	mux.Handle("POST /v1/dishes/{id}/image", app.requireRole(app.uploadDishImage, user.RoleRestaurant))

	// documentation
	mux.Handle("GET /swagger/", httpSwagger.WrapHandler)

	return app.recoverPanic(
		app.requestID(
			app.logRequest(
				app.secureHeaders(
					app.cors(
						app.rateLimit(mux),
					),
				),
			),
		),
	)
}
