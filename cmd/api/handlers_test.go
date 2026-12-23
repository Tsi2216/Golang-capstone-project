package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/tsion/addis-eats-api/internal/notify"
	"github.com/tsion/addis-eats-api/internal/storage"
)

func newTestApp(t *testing.T) *application {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := config{
		port:           "0",
		env:            "test",
		jwtSecret:      "unit-test-secret-key",
		allowedOrigins: []string{"http://localhost:3000"},
		uploadDir:      t.TempDir(),
	}
	app, err := buildApplication(cfg, logger)
	if err != nil {
		t.Fatalf("buildApplication: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		app.hub.Close()
		_ = app.jobs.Shutdown(ctx)
	})
	return app
}

func loginAs(t *testing.T, handler http.Handler, phone, password string) (access, refresh string) {
	t.Helper()
	body := `{"phone":"` + phone + `","password":"` + password + `"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:1234"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login(%s) status = %d, body = %s", phone, rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode login response: %v", err)
	}
	return resp.Data.AccessToken, resp.Data.RefreshToken
}

func doJSON(handler http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	req.RemoteAddr = "10.0.0.1:5000"
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestOrderLifecycleAndScopedListEndToEnd(t *testing.T) {
	app := newTestApp(t)
	h := app.routes()

	almazTok, _ := loginAs(t, h, "0911223344", "password123")
	dawitTok, _ := loginAs(t, h, "0922334455", "password123")
	kategnaTok, _ := loginAs(t, h, "0933445566", "password123")
	bekeleTok, _ := loginAs(t, h, "0955667788", "password123")

	// 1. Validation failure returns 422 with error.fields.
	badOrder := doJSON(h, http.MethodPost, "/v1/orders", almazTok, `{"area":"Unknown","items":[]}`)
	if badOrder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d (%s)", badOrder.Code, badOrder.Body.String())
	}
	var errResp ErrorResponse
	_ = json.Unmarshal(badOrder.Body.Bytes(), &errResp)
	if errResp.Error.Fields["area"] == "" || errResp.Error.Fields["items"] == "" {
		t.Fatalf("expected area and items field errors, got %+v", errResp.Error.Fields)
	}

	// 2. Customer creates an order -> 201 + Location + computed santim total.
	created := doJSON(h, http.MethodPost, "/v1/orders", almazTok, `{"area":"Bole","items":[{"dish_id":"d2","quantity":2}]}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d (%s)", created.Code, created.Body.String())
	}
	if loc := created.Header().Get("Location"); !strings.HasPrefix(loc, "/v1/orders/o-") {
		t.Fatalf("missing or invalid Location header: %q", loc)
	}
	var orderResp OrderResponse
	if err := json.Unmarshal(created.Body.Bytes(), &orderResp); err != nil {
		t.Fatalf("unmarshal order: %v", err)
	}
	// 2 * 55000 = 110000 subtotal; Bole 5000 delivery; 5% service = 5500 -> total 120500.
	if orderResp.Data.TotalSantim != 120500 {
		t.Fatalf("total_santim = %d, want 120500", orderResp.Data.TotalSantim)
	}

	// 3. Cross-user access returns 404 (not 403).
	otherGet := doJSON(h, http.MethodGet, "/v1/orders/"+orderResp.Data.ID, bekeleTok, "")
	if otherGet.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-user order fetch, got %d", otherGet.Code)
	}

	// 4. Scoped list returns distinct totals per role.
	getTotal := func(tok string) int {
		res := doJSON(h, http.MethodGet, "/v1/orders", tok, "")
		if res.Code != http.StatusOK {
			t.Fatalf("list orders status = %d", res.Code)
		}
		var list OrderListResponse
		_ = json.Unmarshal(res.Body.Bytes(), &list)
		return list.Meta.Total
	}
	almazTotal := getTotal(almazTok)
	dawitTotal := getTotal(dawitTok)
	kategnaTotal := getTotal(kategnaTok)
	if almazTotal == dawitTotal || dawitTotal == kategnaTotal || almazTotal == 0 {
		t.Fatalf("expected distinct non-zero totals across roles, got almaz=%d dawit=%d kategna=%d", almazTotal, dawitTotal, kategnaTotal)
	}

	// 5. Illegal transition returns 422 naming both states.
	illegal := doJSON(h, http.MethodPatch, "/v1/orders/"+orderResp.Data.ID, almazTok, `{"status":"delivered"}`)
	if illegal.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for illegal transition, got %d", illegal.Code)
	}
	if !strings.Contains(illegal.Body.String(), "pending") || !strings.Contains(illegal.Body.String(), "delivered") {
		t.Fatalf("expected 422 message to name both states, got %s", illegal.Body.String())
	}

	// 6. Mass assignment rejected with 400.
	mass := doJSON(h, http.MethodPatch, "/v1/orders/"+orderResp.Data.ID, almazTok, `{"status":"cancelled","total_santim":1}`)
	if mass.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for mass assignment field, got %d", mass.Code)
	}

	// 7. Legal transition succeeds.
	cancelRes := doJSON(h, http.MethodPatch, "/v1/orders/"+orderResp.Data.ID, almazTok, `{"status":"cancelled"}`)
	if cancelRes.Code != http.StatusOK {
		t.Fatalf("expected 200 on cancel, got %d (%s)", cancelRes.Code, cancelRes.Body.String())
	}
}

func TestSecurityControlsAndAuthMatrix(t *testing.T) {
	app := newTestApp(t)
	h := app.routes()

	almazTok, almazRefresh := loginAs(t, h, "0911223344", "password123")
	dawitTok, _ := loginAs(t, h, "0922334455", "password123")

	// Unauthenticated protected route -> 401.
	if res := doJSON(h, http.MethodGet, "/v1/orders", "", ""); res.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", res.Code)
	}

	// Wrong role -> 403.
	if res := doJSON(h, http.MethodPost, "/v1/dishes", almazTok, `{"name":"Test","price_santim":1000,"is_fasting":true}`); res.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for customer creating dish, got %d", res.Code)
	}
	if res := doJSON(h, http.MethodPost, "/v1/orders", dawitTok, `{"area":"Bole","items":[{"dish_id":"d1","quantity":1}]}`); res.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for courier creating order, got %d", res.Code)
	}

	// Refresh rotation & reuse detection.
	ref1 := doJSON(h, http.MethodPost, "/v1/auth/refresh", "", `{"refresh_token":"`+almazRefresh+`"}`)
	if ref1.Code != http.StatusOK {
		t.Fatalf("refresh 1 failed: %d (%s)", ref1.Code, ref1.Body.String())
	}
	refReplay := doJSON(h, http.MethodPost, "/v1/auth/refresh", "", `{"refresh_token":"`+almazRefresh+`"}`)
	if refReplay.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on refresh token reuse, got %d", refReplay.Code)
	}

	// Limit clamping on collection.
	clamped := doJSON(h, http.MethodGet, "/v1/dishes?limit=999999999", "", "")
	if clamped.Code != http.StatusOK {
		t.Fatalf("dishes list status = %d", clamped.Code)
	}
	var dishList DishListResponse
	_ = json.Unmarshal(clamped.Body.Bytes(), &dishList)
	if dishList.Meta.Limit != 100 {
		t.Fatalf("meta.limit = %d, want 100", dishList.Meta.Limit)
	}

	// Optional bool false filter (?fasting=false).
	nonFasting := doJSON(h, http.MethodGet, "/v1/dishes?fasting=false", "", "")
	var nfList DishListResponse
	_ = json.Unmarshal(nonFasting.Body.Bytes(), &nfList)
	if nfList.Meta.Total == 0 {
		t.Fatal("expected non-fasting dishes")
	}
	for _, d := range nfList.Data {
		if d.IsFasting {
			t.Fatalf("expected IsFasting=false, got dish %s with true", d.ID)
		}
	}

	// Oversized JSON body -> 400.
	huge := `{"area":"Bole","items":[{"dish_id":"` + strings.Repeat("x", 1<<20+100) + `","quantity":1}]}`
	if res := doJSON(h, http.MethodPost, "/v1/orders", almazTok, huge); res.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for oversized JSON body, got %d", res.Code)
	}

	// Security headers & CORS whitelist.
	req := httptest.NewRequest(http.MethodGet, "/v1/healthcheck", nil)
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("expected no Allow-Origin header for unlisted origin")
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatal("missing required security headers")
	}

	// Brute force login -> 429 with Retry-After after 5 attempts.
	var lastCode int
	var retryAfter string
	for i := 0; i < 6; i++ {
		r := httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(`{"phone":"0911223344","password":"wrongpass1"}`))
		r.RemoteAddr = "198.51.100.77:9999"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		lastCode = w.Code
		retryAfter = w.Header().Get("Retry-After")
	}
	if lastCode != http.StatusTooManyRequests || retryAfter == "" {
		t.Fatalf("expected 429 with Retry-After on 6th login attempt, got %d (Retry-After=%q)", lastCode, retryAfter)
	}
}

type failingStorage struct{}

func (failingStorage) Put(context.Context, string, []byte) error   { return errors.New("disk read-only") }
func (failingStorage) Get(context.Context, string) ([]byte, error) { return nil, storage.ErrNotFound }
func (failingStorage) Delete(context.Context, string) error        { return nil }

type failingAI struct{}

func (failingAI) Triage(context.Context, string) (string, error) { return "", errors.New("upstream 503") }
func (failingAI) TokensTotal() int64                             { return 0 }

func TestAdvancedFeaturesAndGracefulDegradation(t *testing.T) {
	app := newTestApp(t)
	// Point notifier at a closed port to verify order creation succeeds even when SMTP is down.
	app.notifier = notify.NewSMTPNotifier("127.0.0.1:1", "noreply@addiseats.local")
	app.ai = failingAI{}
	h := app.routes()

	almazTok, _ := loginAs(t, h, "0911223344", "password123")
	kategnaTok, _ := loginAs(t, h, "0933445566", "password123")

	// 1. Order still returns 201 even with failing SMTP notifier.
	orderRes := doJSON(h, http.MethodPost, "/v1/orders", almazTok, `{"area":"Bole","items":[{"dish_id":"d1","quantity":1}]}`)
	if orderRes.Code != http.StatusCreated {
		t.Fatalf("expected 201 even when SMTP is down, got %d", orderRes.Code)
	}

	// 2. Complaint still returns 201 and degrades to "uncategorised" when AI errors.
	compRes := doJSON(h, http.MethodPost, "/v1/complaints", almazTok, `{"order_id":"o-seed-1","text":"The food arrived late"}`)
	if compRes.Code != http.StatusCreated {
		t.Fatalf("expected 201 for complaint even when AI errors, got %d (%s)", compRes.Code, compRes.Body.String())
	}
	var compBody ComplaintResponse
	_ = json.Unmarshal(compRes.Body.Bytes(), &compBody)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		c, err := app.complaints.ByID(context.Background(), compBody.Data.ID)
		if err == nil && c.Category == "uncategorised" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	c, _ := app.complaints.ByID(context.Background(), compBody.Data.ID)
	if c.Category != "uncategorised" {
		t.Fatalf("expected degraded category 'uncategorised', got %q", c.Category)
	}

	// 3. Dish image upload & download + fake extension refusal + storage failure leaving dish unchanged.
	uploadImage := func(dishID, tok, filename string, content []byte) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		part, _ := mw.CreateFormFile("image", filename)
		_, _ = part.Write(content)
		_ = mw.Close()

		req := httptest.NewRequest(http.MethodPost, "/v1/dishes/"+dishID+"/image", &buf)
		req.RemoteAddr = "10.0.0.2:5000"
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// Text renamed .jpg -> 422.
	badImg := uploadImage("d1", kategnaTok, "evil.jpg", []byte("not really an image"))
	if badImg.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for spoofed image, got %d", badImg.Code)
	}

	// Valid PNG -> 200 and retrievable via GET.
	pngBytes := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D}
	goodImg := uploadImage("d1", kategnaTok, "dish.png", pngBytes)
	if goodImg.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid PNG upload, got %d (%s)", goodImg.Code, goodImg.Body.String())
	}
	imgGet := doJSON(h, http.MethodGet, "/v1/dishes/d1/image", "", "")
	if imgGet.Code != http.StatusOK || !bytes.Equal(imgGet.Body.Bytes(), pngBytes) {
		t.Fatalf("expected uploaded image bytes back, status=%d", imgGet.Code)
	}

	// Storage error -> 500 and dish image_url remains unchanged.
	prevDish, _ := app.dishes.ByID(context.Background(), "d1")
	app.storage = failingStorage{}
	failImg := uploadImage("d1", kategnaTok, "dish2.png", pngBytes)
	if failImg.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on storage failure, got %d", failImg.Code)
	}
	afterDish, _ := app.dishes.ByID(context.Background(), "d1")
	if afterDish.ImageKey != prevDish.ImageKey {
		t.Fatal("dish image key mutated despite storage failure")
	}

	// 4. WebSocket live status stream over httptest.Server.
	srv := httptest.NewServer(h)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/v1/orders/o-seed-1/stream"
	hdr := http.Header{"Authorization": []string{"Bearer " + almazTok}}
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, hdr)
	if err != nil {
		t.Fatalf("websocket dial: %v", err)
	}
	defer conn.Close()

	var snap map[string]any
	if err := conn.ReadJSON(&snap); err != nil {
		t.Fatalf("read initial snapshot: %v", err)
	}
	if snap["status"] != "pending" {
		t.Fatalf("expected initial snapshot pending, got %v", snap)
	}

	// Restaurant accepts o-seed-1 -> client receives live accepted event.
	patchReq, _ := http.NewRequest(http.MethodPatch, srv.URL+"/v1/orders/o-seed-1", strings.NewReader(`{"status":"accepted"}`))
	patchReq.Header.Set("Authorization", "Bearer "+kategnaTok)
	patchReq.Header.Set("Content-Type", "application/json")
	patchResp, err := http.DefaultClient.Do(patchReq)
	if err != nil || patchResp.StatusCode != http.StatusOK {
		t.Fatalf("patch failed: %v %v", err, patchResp)
	}
	_ = patchResp.Body.Close()

	var live map[string]any
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err := conn.ReadJSON(&live); err != nil {
		t.Fatalf("read live ws event: %v", err)
	}
	if live["status"] != "accepted" {
		t.Fatalf("expected live status accepted, got %v", live)
	}
}

func TestSwaggerUIAndStructuredLogging(t *testing.T) {
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg := config{
		port:           "0",
		env:            "test",
		jwtSecret:      "unit-test-secret-key",
		allowedOrigins: []string{"http://localhost:3000"},
		uploadDir:      t.TempDir(),
	}
	app, err := buildApplication(cfg, logger)
	if err != nil {
		t.Fatalf("buildApplication: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		app.hub.Close()
		_ = app.jobs.Shutdown(ctx)
	}()

	h := app.routes()

	// Swagger UI and OpenAPI JSON are served non-empty.
	uiRes := doJSON(h, http.MethodGet, "/swagger/index.html", "", "")
	if uiRes.Code != http.StatusOK {
		t.Fatalf("GET /swagger/index.html status = %d", uiRes.Code)
	}
	docRes := doJSON(h, http.MethodGet, "/swagger/doc.json", "", "")
	if docRes.Code != http.StatusOK || !strings.Contains(docRes.Body.String(), "Addis Eats API") || !strings.Contains(docRes.Body.String(), "bearerAuth") {
		t.Fatalf("unexpected /swagger/doc.json response: status=%d", docRes.Code)
	}

	// Healthcheck must not emit INFO request logs.
	logBuf.Reset()
	hc := doJSON(h, http.MethodGet, "/v1/healthcheck", "", "")
	if hc.Code != http.StatusOK {
		t.Fatalf("healthcheck status = %d", hc.Code)
	}
	if strings.Contains(logBuf.String(), "request completed") {
		t.Fatalf("healthcheck should be quiet, got log: %s", logBuf.String())
	}

	// Authenticated request logs exactly one structured JSON line with required fields and no secrets.
	almazTok, _ := loginAs(t, h, "0911223344", "password123")
	logBuf.Reset()
	ordersRes := doJSON(h, http.MethodGet, "/v1/orders", almazTok, "")
	if ordersRes.Code != http.StatusOK {
		t.Fatalf("orders status = %d", ordersRes.Code)
	}

	var entry map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(logBuf.Bytes()), &entry); err != nil {
		t.Fatalf("expected single JSON log line, got %q (%v)", logBuf.String(), err)
	}
	for _, field := range []string{"time", "level", "msg", "method", "path", "status", "duration_ms", "bytes", "request_id", "user_id", "role"} {
		if _, ok := entry[field]; !ok {
			t.Fatalf("missing log field %q in %v", field, entry)
		}
	}
	if entry["user_id"] != "u-almaz" || entry["role"] != "customer" {
		t.Fatalf("unexpected log identity fields: %v", entry)
	}
}
