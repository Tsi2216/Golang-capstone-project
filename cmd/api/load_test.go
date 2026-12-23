package main

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
)

func TestThroughput200Requests20ConcurrentNo500s(t *testing.T) {
	app := newTestApp(t)
	h := app.routes()

	const totalRequests = 200
	const workers = 20
	perWorker := totalRequests / workers

	var serverErrors atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)

	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				req := httptest.NewRequest(http.MethodGet, "/v1/dishes", nil)
				req.RemoteAddr = "10.10.0.5:4000"
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if rec.Code >= 500 || rec.Code != http.StatusOK {
					serverErrors.Add(1)
				}
			}
		}()
	}

	wg.Wait()
	if got := serverErrors.Load(); got != 0 {
		t.Fatalf("expected 0 errors across %d concurrent requests, got %d", totalRequests, got)
	}
}
