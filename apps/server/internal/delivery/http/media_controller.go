package http

import (
	"errors"
	"io"
	"mime/multipart"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

type MediaController struct {
	Log      *logrus.Logger
	UseCase  *usecase.MediaUseCase
	Branding *usecase.BrandingUseCase
}

func NewMediaController(u *usecase.MediaUseCase, b *usecase.BrandingUseCase, l *logrus.Logger) *MediaController {
	return &MediaController{Log: l, UseCase: u, Branding: b}
}

// parts streams a multipart body one part at a time, so an oversize upload is cut off, not buffered.
func parts(ctx *fiber.Ctx) (*multipart.Reader, error) {
	if len(ctx.Body()) > model.MaxMultipartBytes {
		return nil, model.ProblemMediaTooLarge()
	}
	boundary := ""
	if i := strings.Index(ctx.Get(fiber.HeaderContentType), "boundary="); i >= 0 {
		boundary = strings.Trim(ctx.Get(fiber.HeaderContentType)[i+9:], `"`)
	}
	if !strings.HasPrefix(ctx.Get(fiber.HeaderContentType), "multipart/form-data") || boundary == "" {
		return nil, model.ProblemInvalidInput("Kirim foto sebagai multipart.")
	}
	return multipart.NewReader(strings.NewReader(string(ctx.Body())), boundary), nil
}

func (c *MediaController) Upload(ctx *fiber.Ctx) error {
	reader, err := parts(ctx)
	if err != nil {
		return err
	}
	for {
		part, err := reader.NextPart()
		if err != nil {
			return model.ProblemInvalidInput("Bagian \"file\" tidak ditemukan.")
		}
		if part.FormName() != "file" {
			continue
		}
		out, err := c.UseCase.Upload(ctx.UserContext(), part)
		if err != nil {
			return err
		}
		return Respond(ctx, fiber.StatusCreated, out)
	}
}

// Serve is public: guests load menu photos without a session. Content addressed, so immutable.
func (c *MediaController) Serve(ctx *fiber.Ctx) error {
	variant, found := strings.CutSuffix(ctx.Params("file"), ".jpg")
	if !found {
		return fiber.ErrNotFound
	}
	id := ctx.Params("id")
	f, err := c.UseCase.Open(id, variant)
	if err != nil {
		return fiber.ErrNotFound
	}
	defer f.Close()
	return serveImage(ctx, f, `"`+id+variant+`"`, "public, max-age=31536000, immutable")
}

func serveImage(ctx *fiber.Ctx, f io.ReadSeeker, etag, cache string) error {
	ctx.Set(fiber.HeaderContentType, "image/jpeg")
	ctx.Set(fiber.HeaderCacheControl, cache)
	ctx.Set("X-Content-Type-Options", "nosniff")
	ctx.Set(fiber.HeaderETag, etag)
	if ctx.Get(fiber.HeaderIfNoneMatch) == etag {
		return ctx.SendStatus(fiber.StatusNotModified)
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	return ctx.Send(b)
}

// PostQRIS takes multipart "merchant_name" (optional, must precede the file) and "file".
func (c *MediaController) PostQRIS(ctx *fiber.Ctx) error {
	reader, err := parts(ctx)
	if err != nil {
		return err
	}
	actor := staff(ctx)
	var merchant string
	var haveMerchant bool
	var mediaID string
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return model.ProblemInvalidInput("Multipart rusak.")
		}
		switch part.FormName() {
		case "merchant_name":
			b, _ := io.ReadAll(io.LimitReader(part, 1024))
			if mediaID != "" {
				return model.ProblemInvalidInput("Kirim merchant_name sebelum berkas.")
			}
			merchant, haveMerchant = string(b), true
		case "file":
			if mediaID != "" {
				return model.ProblemInvalidInput("Hanya satu berkas.")
			}
			// merchant_name must precede the file so a bad name never leaves an orphan upload.
			if !haveMerchant {
				cur, err := c.Branding.QRISView(ctx.UserContext())
				if err != nil {
					return err
				}
				merchant = cur.MerchantName
			}
			if !usecase.ValidMerchantName(strings.TrimSpace(merchant)) {
				return model.ProblemInvalidInput("Nama merchant wajib, maksimal 60 karakter, dan kirim sebelum berkas.")
			}
			out, err := c.UseCase.Upload(ctx.UserContext(), part)
			if err != nil {
				return err
			}
			mediaID = out.Media.ID
		}
	}
	if mediaID == "" {
		return model.ProblemInvalidInput("Bagian \"file\" tidak ditemukan.")
	}
	if strings.TrimSpace(merchant) == "" {
		cur, err := c.Branding.QRISView(ctx.UserContext())
		if err != nil {
			return err
		}
		merchant = cur.MerchantName
	}
	if err := c.Branding.SetQRIS(ctx.UserContext(), mediaID, merchant, actor.ID, actor.Role); err != nil {
		return err
	}
	v, err := c.Branding.QRISView(ctx.UserContext())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, v)
}

// QRISImage is the guest-facing QRIS: saved image first, the env file while nothing is saved.
func (c *MediaController) QRISImage(ctx *fiber.Ctx) error {
	_, mediaID, ok, err := c.Branding.ActiveQRIS(ctx.UserContext())
	if err != nil {
		return err
	}
	if !ok {
		return fiber.NewError(fiber.StatusNotFound, "Hubungi kasir untuk pembayaran.")
	}
	if mediaID == "" {
		env := c.Branding.Env
		ctx.Set(fiber.HeaderCacheControl, "no-cache")
		ctx.Set("X-Content-Type-Options", "nosniff")
		ctx.Set(fiber.HeaderContentType, env.Mime)
		return ctx.Send(env.Image)
	}
	f, err := c.UseCase.Open(mediaID, model.MediaCard)
	if err != nil {
		return fiber.NewError(fiber.StatusNotFound, "Hubungi kasir untuk pembayaran.")
	}
	defer f.Close()
	return serveImage(ctx, f, `"`+mediaID+`"`, "no-cache")
}
