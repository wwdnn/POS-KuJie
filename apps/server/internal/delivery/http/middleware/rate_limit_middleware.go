package middleware

import (
	"strconv"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/thekujie/server/internal/model"
)

// NewRateLimit: sliding window per IP; ponytail: in-memory per proses, pindah ke DB bila multi-instance.
func NewRateLimit(max int, window time.Duration, blocked func() *model.Problem) fiber.Handler {
	var mu sync.Mutex
	hits := map[string][]time.Time{}
	return func(ctx *fiber.Ctx) error {
		ip, now := ctx.IP(), time.Now()
		mu.Lock()
		kept := hits[ip][:0]
		for _, t := range hits[ip] {
			if now.Sub(t) < window {
				kept = append(kept, t)
			}
		}
		if len(kept) >= max {
			hits[ip] = kept
			wait := window - now.Sub(kept[0])
			mu.Unlock()
			secs := int(wait.Seconds()) + 1
			ctx.Set(fiber.HeaderRetryAfter, strconv.Itoa(secs))
			return blocked()
		}
		hits[ip] = append(kept, now)
		if len(hits) > 10000 {
			for k, v := range hits {
				if now.Sub(v[len(v)-1]) >= window {
					delete(hits, k)
				}
			}
		}
		mu.Unlock()
		return ctx.Next()
	}
}
