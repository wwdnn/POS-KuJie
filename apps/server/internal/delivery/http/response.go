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

// Respond writes the success envelope every endpoint of the API shares:
// {"data": ..., "meta": {"server_time", "request_id"}}.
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

// Decode parses a JSON body strictly: unknown fields and trailing data are
// rejected, as in the previous API. The body size cap lives in the Fiber config.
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

// cursorKey signs history cursors. Set CURSOR_SECRET so cursors survive a
// restart; without it a random key lives for one process.
// ponytail: per-process fallback key, a restart invalidates open cursors (400, client restarts the list).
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
