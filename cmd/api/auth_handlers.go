package main

import (
	"errors"
	"net/http"

	"github.com/tsion/addis-eats-api/internal/user"
	"github.com/tsion/addis-eats-api/internal/validator"
	"golang.org/x/crypto/bcrypt"
)

type loginRequest struct {
	Phone    string `json:"phone" example:"0911223344"`
	Password string `json:"password" example:"password123"`
}

func (in *loginRequest) Validate(v *validator.Validator) string {
	norm, ok := validator.NormalizeEthiopianPhone(in.Phone)
	v.Check(ok, "phone", "must be a valid Ethiopian mobile number (09xxxxxxxx or +2519xxxxxxxx)")
	v.Check(len(in.Password) >= 8 && len(in.Password) <= 72, "password", "must be between 8 and 72 characters")
	return norm
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

func (in *refreshRequest) Validate(v *validator.Validator) {
	v.Check(in.RefreshToken != "", "refresh_token", "must be provided")
}

// login godoc
// @Summary      Authenticate user
// @Description  Exchanges an Ethiopian mobile number and password for a short-lived HS256 access token and rotating refresh token.
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        body  body      loginRequest  true  "Credentials"
// @Success      200   {object}  TokenPairResponse
// @Failure      400   {object}  ErrorResponse  "malformed JSON or unknown field"
// @Failure      401   {object}  ErrorResponse  "invalid credentials"
// @Failure      422   {object}  ErrorResponse  "validation failed"
// @Failure      429   {object}  ErrorResponse  "rate limited"
// @Failure      500   {object}  ErrorResponse  "internal error"
// @Router       /auth/login [post]
func (app *application) login(w http.ResponseWriter, r *http.Request) {
	var in loginRequest
	if err := app.decodeJSON(w, r, &in); err != nil {
		app.badRequest(w, err.Error())
		return
	}

	v := validator.New()
	phone := in.Validate(v)
	if !v.Valid() {
		app.failedValidation(w, v.Errors)
		return
	}

	if ok, retry := app.loginLimiter.allow(clientIP(r) + ":" + phone); !ok {
		app.rateLimitExceeded(w, retry)
		return
	}

	u, err := app.users.ByPhone(r.Context(), phone)
	if err != nil {
		if errors.Is(err, user.ErrNotFound) {
			// Run dummy bcrypt check so unknown phones match wrong-password timing.
			_ = bcrypt.CompareHashAndPassword(user.DummyPasswordHash, []byte(in.Password))
			app.invalidCredentials(w)
			return
		}
		app.serverError(w, r, err)
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(in.Password)); err != nil {
		app.invalidCredentials(w)
		return
	}

	pair, err := app.auth.NewPair(r.Context(), u.ID, u.Role)
	if err != nil {
		app.serverError(w, r, err)
		return
	}

	app.writeJSON(w, http.StatusOK, envelope{"data": pair}, nil)
}

// refresh godoc
// @Summary      Rotate refresh token
// @Description  Exchanges a valid refresh token for a new access and refresh token pair. Reusing a rotated refresh token revokes the session.
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        body  body      refreshRequest  true  "Refresh token"
// @Success      200   {object}  TokenPairResponse
// @Failure      400   {object}  ErrorResponse  "malformed JSON or unknown field"
// @Failure      401   {object}  ErrorResponse  "invalid, expired, or reused refresh token"
// @Failure      422   {object}  ErrorResponse  "validation failed"
// @Failure      429   {object}  ErrorResponse  "rate limited"
// @Failure      500   {object}  ErrorResponse  "internal error"
// @Router       /auth/refresh [post]
func (app *application) refresh(w http.ResponseWriter, r *http.Request) {
	var in refreshRequest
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

	pair, err := app.auth.Rotate(r.Context(), in.RefreshToken)
	if err != nil {
		app.invalidCredentials(w)
		return
	}

	app.writeJSON(w, http.StatusOK, envelope{"data": pair}, nil)
}
