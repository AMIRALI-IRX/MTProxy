package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// Expired keys are swept so one-off client IPs cannot grow the map forever,
// and unmatched routes share a bucket instead of keying by raw URL.
func TestRateLimiterSweepsAndBucketsUnmatched(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rl := NewRateLimiter(2, time.Minute)
	rl.hits["1.2.3.4|/old"] = []time.Time{time.Now().Add(-time.Hour)}
	r := gin.New()
	r.Use(rl.Middleware())
	r.GET("/x", func(c *gin.Context) { c.Status(http.StatusOK) })

	for i := 0; i < 3; i++ {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/no-such-route-abc", nil)
		req.RemoteAddr = "5.6.7.8:1234"
		r.ServeHTTP(w, req)
		if i < 2 && w.Code != http.StatusNotFound {
			t.Fatalf("request %d: got %d, want 404", i, w.Code)
		}
		if i == 2 && w.Code != http.StatusTooManyRequests {
			t.Fatalf("unmatched routes must share a rate bucket, got %d", w.Code)
		}
	}
	if _, ok := rl.hits["1.2.3.4|/old"]; ok {
		t.Error("expired rate-limit key was not swept")
	}
}
