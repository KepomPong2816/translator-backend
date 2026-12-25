package license

import (
	"errors"
	"net/http"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/licensing"
	"app/models"
	"app/services"
)

type RedeemInput struct {
	Code string `json:"code"`
}

func (f *RedeemInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Code, rule.Required, rule.Max(64)),
	)
}

func Redeem(r *web.Request) *web.Response {
	form, err := r.Validate[RedeemInput]()
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	usage, err := services.From(r).Licensing.RedeemKey(r, user, form.Code)
	if err != nil {
		switch {
		case errors.Is(err, licensing.ErrInvalidLicenseKey):
			return web.JSON(map[string]any{
				"success": false,
				"error": map[string]any{
					"code":    "invalid_license_key",
					"message": "License key not found.",
				},
			}).WithStatus(http.StatusNotFound)
		case errors.Is(err, licensing.ErrLicenseKeyUsed):
			return web.JSON(map[string]any{
				"success": false,
				"error": map[string]any{
					"code":    "license_key_used",
					"message": "License key has already been redeemed.",
				},
			}).WithStatus(http.StatusConflict)
		default:
			return web.Fail(err)
		}
	}

	return web.JSON(map[string]any{
		"success": true,
		"data": map[string]any{
			"plan":            usage.Plan,
			"plan_expires_at": usage.PlanExpiresAt,
			"usage":           usage,
		},
	})
}
