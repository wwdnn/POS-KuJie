package http

import (
	"strconv"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/delivery/http/middleware"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

type AuthController struct {
	Log     *logrus.Logger
	UseCase *usecase.AuthUseCase
	limiter *loginLimiter
}

func NewAuthController(useCase *usecase.AuthUseCase, logger *logrus.Logger) *AuthController {
	return &AuthController{Log: logger, UseCase: useCase, limiter: newLoginLimiter()}
}

// loginLimiter throttles password guessing per client address: username
// lockout alone lets an attacker rotate usernames from the same machine.
// ponytail: in-memory per process; move to the DB if the API ever runs on several instances.
type loginLimiter struct {
	mu      sync.Mutex
	window  time.Duration
	max     int
	buckets map[string]loginBucket
}

type loginBucket struct {
	count int
	start time.Time
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{window: 5 * time.Minute, max: 20, buckets: map[string]loginBucket{}}
}

// allow reports whether the attempt may proceed, and how long to wait if not.
func (l *loginLimiter) allow(client string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.buckets[client]
	if b.start.IsZero() || now.Sub(b.start) >= l.window {
		b = loginBucket{start: now}
	}
	b.count++
	l.buckets[client] = b
	if b.count > l.max {
		return false, l.window - now.Sub(b.start)
	}
	return true, 0
}

func retryAfter(ctx *fiber.Ctx, d time.Duration) {
	seconds := int(d.Seconds())
	if seconds < 1 {
		seconds = 1
	}
	ctx.Set(fiber.HeaderRetryAfter, strconv.Itoa(seconds))
}

func (c *AuthController) Login(ctx *fiber.Ctx) error {
	request := new(model.LoginRequest)
	if err := Decode(ctx, request); err != nil || request.Username == "" || request.Password == "" {
		return model.ProblemInvalidInput("Username dan kata sandi wajib diisi.")
	}
	now := time.Now().UTC()
	if ok, wait := c.limiter.allow(ctx.IP(), now); !ok {
		retryAfter(ctx, wait)
		return model.ProblemRateLimited()
	}
	request.DeviceID, request.At = ctx.Get("X-Device-Id"), now
	response, err := c.UseCase.Login(ctx.UserContext(), request)
	if err != nil {
		if p, ok := err.(*model.Problem); ok && p.Code == "RATE_LIMITED" {
			retryAfter(ctx, usecase.LoginLockout)
		}
		return err
	}
	return Respond(ctx, fiber.StatusOK, response)
}

func (c *AuthController) Logout(ctx *fiber.Ctx) error {
	c.UseCase.Logout(ctx.UserContext(), middleware.GetStaffToken(ctx))
	return Respond(ctx, fiber.StatusOK, map[string]bool{"logged_out": true})
}

func (c *AuthController) Me(ctx *fiber.Ctx) error {
	return Respond(ctx, fiber.StatusOK, middleware.GetStaff(ctx))
}
