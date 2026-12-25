package config

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/utils"
	"github.com/spf13/viper"
	"github.com/thekujie/server/internal/model"
)

func NewFiber(_ *viper.Viper) *fiber.App {
	return fiber.New(fiber.Config{
		AppName:        "thekujie",
		ErrorHandler:   NewErrorHandler(),
		ReadTimeout:    30 * time.Second,
		WriteTimeout:   60 * time.Second,
		IdleTimeout:    120 * time.Second,
		BodyLimit:      model.MaxMultipartBytes, // JSON routes are held to 1 MiB (tech-spec 7.1) in Bootstrap; photo uploads get 2 MiB
		ReadBufferSize: 1 << 16,
		// Caddy (127.0.0.1) menaruh IP asli di X-Forwarded-For; tanpa ini semua klien terlihat sebagai 127.0.0.1.
		ProxyHeader:             fiber.HeaderXForwardedFor,
		EnableTrustedProxyCheck: true,
		TrustedProxies:          []string{"127.0.0.1", "::1"},
	})
}

func NewErrorHandler() fiber.ErrorHandler {
	return func(c *fiber.Ctx, err error) error {
		var p *model.Problem
		if !errors.As(err, &p) {
			status, detail := fiber.StatusInternalServerError, "Terjadi kesalahan pada server."
			var fe *fiber.Error
			if errors.As(err, &fe) {
				status = fe.Code
				if status < 500 {
					detail = fe.Message
				}
			}
			p = model.NewProblem(status, strings.ToUpper(strings.ReplaceAll(utils.StatusMessage(status), " ", "_")), utils.StatusMessage(status), detail)
		}
		body, _ := json.Marshal(p.Body())
		c.Set(fiber.HeaderContentType, "application/problem+json")
		return c.Status(p.Status).Send(body)
	}
}
