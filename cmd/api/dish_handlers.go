package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/tsion/addis-eats-api/internal/menu"
	"github.com/tsion/addis-eats-api/internal/storage"
	"github.com/tsion/addis-eats-api/internal/upload"
	"github.com/tsion/addis-eats-api/internal/validator"
)

type createDishRequest struct {
	Name        string `json:"name" example:"Special Beyaynetu"`
	PriceSantim int    `json:"price_santim" example:"35000"`
	IsFasting   bool   `json:"is_fasting" example:"true"`
}

func (in *createDishRequest) Validate(v *validator.Validator) {
	name := strings.TrimSpace(in.Name)
	v.Check(name != "", "name", "must be provided")
	v.Check(len(name) <= 120, "name", "must not exceed 120 characters")
	v.Check(in.PriceSantim > 0 && in.PriceSantim <= 10_000_000, "price_santim", "must be between 1 and 10000000 santim")
}

type updateDishRequest struct {
	Name        *string `json:"name"`
	PriceSantim *int    `json:"price_santim"`
	IsFasting   *bool   `json:"is_fasting"`
	IsAvailable *bool   `json:"is_available"`
}

func (in *updateDishRequest) Validate(v *validator.Validator) {
	v.Check(in.Name != nil || in.PriceSantim != nil || in.IsFasting != nil || in.IsAvailable != nil, "body", "at least one field must be provided")
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		v.Check(name != "", "name", "must not be empty")
		v.Check(len(name) <= 120, "name", "must not exceed 120 characters")
	}
	if in.PriceSantim != nil {
		v.Check(*in.PriceSantim > 0 && *in.PriceSantim <= 10_000_000, "price_santim", "must be between 1 and 10000000 santim")
	}
}

// listDishes godoc
// @Summary      List dishes
// @Description  Returns a filtered, paginated list of menu dishes. Limit is clamped to 1..100.
// @Tags         dishes
// @Produce      json
// @Param        fasting        query     boolean  false  "Filter by fasting status (true/false)"
// @Param        available      query     boolean  false  "Filter by availability (true/false)"
// @Param        restaurant_id  query     string   false  "Filter by restaurant ID"
// @Param        page           query     integer  false  "Page number (default 1)"
// @Param        limit          query     integer  false  "Page size (default 20, max 100)"
// @Success      200            {object}  DishListResponse
// @Failure      422            {object}  ErrorResponse  "invalid query parameter"
// @Failure      429            {object}  ErrorResponse  "rate limited"
// @Failure      500            {object}  ErrorResponse  "internal error"
// @Router       /dishes [get]
func (app *application) listDishes(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	v := validator.New()

	f := menu.Filter{
		RestaurantID: strings.TrimSpace(qs.Get("restaurant_id")),
		IsFasting:    readOptionalBool(qs, "fasting", v),
		Available:    readOptionalBool(qs, "available", v),
	}
	page := readInt(qs, "page", 1, v)
	limit := readInt(qs, "limit", 20, v)
	v.Check(page >= 1, "page", "must be at least 1")
	v.Check(limit >= 1, "limit", "must be at least 1")
	if !v.Valid() {
		app.failedValidation(w, v.Errors)
		return
	}
	limit = clamp(limit, 1, 100)

	dishes, total, err := app.dishes.Page(r.Context(), f, page, limit)
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	app.writeJSON(w, http.StatusOK, envelope{
		"data": dishes,
		"meta": newPageMeta(page, limit, total),
	}, nil)
}

// showDish godoc
// @Summary      Get a dish
// @Description  Returns a single dish by ID.
// @Tags         dishes
// @Produce      json
// @Param        id   path      string  true  "Dish ID"
// @Success      200  {object}  DishResponse
// @Failure      404  {object}  ErrorResponse  "dish not found"
// @Failure      429  {object}  ErrorResponse  "rate limited"
// @Failure      500  {object}  ErrorResponse  "internal error"
// @Router       /dishes/{id} [get]
func (app *application) showDish(w http.ResponseWriter, r *http.Request) {
	d, err := app.dishes.ByID(r.Context(), r.PathValue("id"))
	if err != nil {
		app.handleError(w, r, err)
		return
	}
	app.writeJSON(w, http.StatusOK, envelope{"data": d}, nil)
}

// createDish godoc
// @Summary      Create a dish
// @Description  Adds a new dish to the authenticated restaurant's own menu.
// @Tags         dishes
// @Accept       json
// @Produce      json
// @Security     bearerAuth
// @Param        body  body      createDishRequest  true  "Dish payload"
// @Success      201   {object}  DishResponse
// @Failure      400   {object}  ErrorResponse  "malformed JSON or unknown field"
// @Failure      401   {object}  ErrorResponse  "authentication required"
// @Failure      403   {object}  ErrorResponse  "restaurant role required"
// @Failure      422   {object}  ErrorResponse  "validation failed"
// @Failure      429   {object}  ErrorResponse  "rate limited"
// @Failure      500   {object}  ErrorResponse  "internal error"
// @Router       /dishes [post]
func (app *application) createDish(w http.ResponseWriter, r *http.Request) {
	var in createDishRequest
	if err := app.decodeJSON(w, r, &in); err != nil {
		app.badRequest(w, err.Error())
		return
	}

	v := validator.New()
	in.Validate(v)
	if !v.Valid() {
		app.failedValidation(w, v.Errors)
		return
	}

	claims := claimsFrom(r)
	d := menu.NewDish(claims.Sub, strings.TrimSpace(in.Name), in.PriceSantim, in.IsFasting)

	if err := app.dishes.Create(r.Context(), d); err != nil {
		app.handleError(w, r, err)
		return
	}

	headers := http.Header{"Location": []string{fmt.Sprintf("/v1/dishes/%s", d.ID)}}
	app.writeJSON(w, http.StatusCreated, envelope{"data": d}, headers)
}

// updateDish godoc
// @Summary      Edit a dish
// @Description  Updates fields on a dish owned by the authenticated restaurant. Returns 404 if owned by another restaurant.
// @Tags         dishes
// @Accept       json
// @Produce      json
// @Security     bearerAuth
// @Param        id    path      string             true  "Dish ID"
// @Param        body  body      updateDishRequest  true  "Fields to update"
// @Success      200   {object}  DishResponse
// @Failure      400   {object}  ErrorResponse  "malformed JSON or unknown field"
// @Failure      401   {object}  ErrorResponse  "authentication required"
// @Failure      403   {object}  ErrorResponse  "restaurant role required"
// @Failure      404   {object}  ErrorResponse  "dish not found"
// @Failure      422   {object}  ErrorResponse  "validation failed"
// @Failure      429   {object}  ErrorResponse  "rate limited"
// @Failure      500   {object}  ErrorResponse  "internal error"
// @Router       /dishes/{id} [patch]
func (app *application) updateDish(w http.ResponseWriter, r *http.Request) {
	var in updateDishRequest
	if err := app.decodeJSON(w, r, &in); err != nil {
		app.badRequest(w, err.Error())
		return
	}

	v := validator.New()
	in.Validate(v)
	if !v.Valid() {
		app.failedValidation(w, v.Errors)
		return
	}

	d, err := app.dishes.ByID(r.Context(), r.PathValue("id"))
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	claims := claimsFrom(r)
	if !app.canModifyDish(claims, d) {
		app.notFound(w, "dish not found")
		return
	}

	if in.Name != nil {
		d.Name = strings.TrimSpace(*in.Name)
	}
	if in.PriceSantim != nil {
		d.PriceSantim = *in.PriceSantim
	}
	if in.IsFasting != nil {
		d.IsFasting = *in.IsFasting
	}
	if in.IsAvailable != nil {
		d.IsAvailable = *in.IsAvailable
	}

	if err := app.dishes.Update(r.Context(), d); err != nil {
		app.handleError(w, r, err)
		return
	}

	app.writeJSON(w, http.StatusOK, envelope{"data": d}, nil)
}

// uploadDishImage godoc
// @Summary      Upload a dish image
// @Description  Uploads a JPEG, PNG, or WebP image (max 2 MiB) for a dish owned by the authenticated restaurant. Content type is sniffed from bytes.
// @Tags         dishes
// @Accept       multipart/form-data
// @Produce      json
// @Security     bearerAuth
// @Param        id     path      string  true  "Dish ID"
// @Param        image  formData  file    true  "Image file (JPEG, PNG, or WebP, max 2 MiB)"
// @Success      200    {object}  DishResponse
// @Failure      400    {object}  ErrorResponse  "malformed multipart body or file too large"
// @Failure      401    {object}  ErrorResponse  "authentication required"
// @Failure      403    {object}  ErrorResponse  "restaurant role required"
// @Failure      404    {object}  ErrorResponse  "dish not found"
// @Failure      422    {object}  ErrorResponse  "unsupported or empty image"
// @Failure      429    {object}  ErrorResponse  "rate limited"
// @Failure      500    {object}  ErrorResponse  "storage failure; dish left unchanged"
// @Router       /dishes/{id}/image [post]
func (app *application) uploadDishImage(w http.ResponseWriter, r *http.Request) {
	d, err := app.dishes.ByID(r.Context(), r.PathValue("id"))
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	claims := claimsFrom(r)
	if !app.canModifyDish(claims, d) {
		app.notFound(w, "dish not found")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, upload.MaxImageBytes+4096)
	if err := r.ParseMultipartForm(upload.MaxImageBytes); err != nil {
		app.badRequest(w, "invalid or oversized multipart upload")
		return
	}

	file, _, err := r.FormFile("image")
	if err != nil {
		app.badRequest(w, "form field \"image\" is required")
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, upload.MaxImageBytes+1))
	if err != nil {
		app.badRequest(w, "could not read uploaded file")
		return
	}

	ct, key, err := upload.ValidateAndGenerateKey(data)
	if err != nil {
		if errors.Is(err, upload.ErrTooLarge) {
			app.badRequest(w, err.Error())
			return
		}
		app.failedValidation(w, map[string]string{"image": err.Error()})
		return
	}

	if err := app.storage.Put(r.Context(), key, data); err != nil {
		app.serverError(w, r, err)
		return
	}

	oldKey := d.ImageKey
	d.ImageKey = key
	d.ImageType = ct
	d.ImageURL = fmt.Sprintf("/v1/dishes/%s/image", d.ID)

	if err := app.dishes.Update(r.Context(), d); err != nil {
		_ = app.storage.Delete(r.Context(), key)
		app.handleError(w, r, err)
		return
	}

	if oldKey != "" && oldKey != key {
		_ = app.storage.Delete(r.Context(), oldKey)
	}

	app.writeJSON(w, http.StatusOK, envelope{"data": d}, nil)
}

// showDishImage godoc
// @Summary      Download a dish image
// @Description  Serves the uploaded image bytes for a dish.
// @Tags         dishes
// @Produce      image/jpeg,image/png,image/webp
// @Param        id   path      string  true  "Dish ID"
// @Success      200  {file}    binary
// @Failure      404  {object}  ErrorResponse  "dish or image not found"
// @Failure      429  {object}  ErrorResponse  "rate limited"
// @Failure      500  {object}  ErrorResponse  "internal error"
// @Router       /dishes/{id}/image [get]
func (app *application) showDishImage(w http.ResponseWriter, r *http.Request) {
	d, err := app.dishes.ByID(r.Context(), r.PathValue("id"))
	if err != nil {
		app.handleError(w, r, err)
		return
	}
	if d.ImageKey == "" {
		app.notFound(w, "dish image not found")
		return
	}

	data, err := app.storage.Get(r.Context(), d.ImageKey)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			app.notFound(w, "dish image not found")
			return
		}
		app.serverError(w, r, err)
		return
	}

	w.Header().Set("Content-Type", d.ImageType)
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
