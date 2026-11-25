package http

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/thekujie/server/internal/model"
)

func Respond(ctx *fiber.Ctx, status int, data any) error {
	rid := make([]byte, 16)
	_, _ = rand.Read(rid)
	body, err := json.Marshal(map[string]any{
		"data": data,
		"meta": map[string]any{"server_time": time.Now().UTC().Format(time.RFC3339), "request_id": hex.EncodeToString(rid)},
	})
	if err != nil {
		return err
	}

	ctx.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)

	return ctx.Status(status).Send(append(body, '\n'))
}

func Decode(ctx *fiber.Ctx, v any) error {
	d := json.NewDecoder(bytes.NewReader(ctx.Body()))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}

	var trailing any
	if err := d.Decode(&trailing); err != io.EOF {
		return io.ErrUnexpectedEOF
	}

	return nil
}

// ponytail: without CURSOR_SECRET a per-process key is used; restart invalidates open cursors.
var cursorKey = func() []byte {
	if s := os.Getenv("CURSOR_SECRET"); s != "" {
		return []byte(s)
	}
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	return k
}()

func SignCursor(c model.Cursor) string {
	raw, _ := json.Marshal(c)
	mac := hmac.New(sha256.New, cursorKey)
	mac.Write(raw)
	return base64.RawURLEncoding.EncodeToString(raw) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func ParseCursor(s string) (*model.Cursor, bool) {
	body, sig, found := strings.Cut(s, ".")
	if !found {
		return nil, false
	}

	raw, err1 := base64.RawURLEncoding.DecodeString(body)
	got, err2 := base64.RawURLEncoding.DecodeString(sig)
	if err1 != nil || err2 != nil {
		return nil, false
	}

	mac := hmac.New(sha256.New, cursorKey)
	mac.Write(raw)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return nil, false
	}

	var c model.Cursor
	if json.Unmarshal(raw, &c) != nil || c.ID == "" {
		return nil, false
	}

	return &c, true
}
