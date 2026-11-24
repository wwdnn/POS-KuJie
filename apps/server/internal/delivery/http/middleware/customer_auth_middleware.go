package middleware

import (
	"crypto/subtle"
	"net/http"

	"github.com/gofiber/fiber/v2"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

const (
	// CustomerCookie is the HttpOnly cookie that carries the raw session token.
	CustomerCookie  = "customer_session"
	customerKey     = "customer_session"
	csrfHeader      = "X-CSRF-Token"
	fetchSiteHeader = "Sec-Fetch-Site"
)

// NewCustomerAuth resolves the customer cookie to a live session and, for any
// mutating method, requires the session's CSRF token (X-CSRF-Token) and
// refuses requests the browser labels cross-site. Reads pass without a token.
func NewCustomerAuth(customerSessionUseCase *usecase.CustomerSessionUseCase) fiber.Handler {
	return func(ctx *fiber.Ctx) error {
		cookie := ctx.Cookies(CustomerCookie)
		if cookie == "" {
			return model.ProblemUnauthorized("Sesi pelanggan tidak tersedia.")
		}
		session, err := customerSessionUseCase.ByToken(ctx.UserContext(), cookie)
		if err != nil {
			return model.ProblemUnauthorized("Sesi pelanggan tidak valid.")
		}
		switch ctx.Method() {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			switch ctx.Get(fetchSiteHeader) {
			case "", "same-origin", "same-site", "none":
			default:
				return model.ProblemForbidden2("Permintaan ditolak", "Permintaan berasal dari situs lain.")
			}
			if session.CSRFToken == "" || subtle.ConstantTimeCompare([]byte(ctx.Get(csrfHeader)), []byte(session.CSRFToken)) != 1 {
				return model.ProblemForbidden2("Permintaan ditolak", "Token keamanan tidak valid.")
			}
		}
		ctx.Locals(customerKey, session)
		return ctx.Next()
	}
}

// GetCustomerSession returns the session (only valid after NewCustomerAuth).
func GetCustomerSession(ctx *fiber.Ctx) *model.CustomerSessionResponse {
	return ctx.Locals(customerKey).(*model.CustomerSessionResponse)
}
