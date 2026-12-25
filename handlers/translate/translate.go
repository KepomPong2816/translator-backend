package translate

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/middleware"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/licensing"
	"app/models"
	"app/services"
)

type TranslateInput struct {
	Text       string `json:"text"`
	TargetLang string `json:"target_lang"`
	SourceLang string `json:"source_lang"`
}

func (f *TranslateInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Text, rule.Required, rule.Min(1), rule.Max(2000)),
		rule.Field(&f.TargetLang, rule.Required, rule.Min(2), rule.Max(10)),
		rule.Field(&f.SourceLang, rule.Min(2), rule.Max(10)),
	)
}

// Throttle applies the per-user translation rate limit from TRANSLATION_RATE_LIMIT
// (if explicitly overridden) or from the user's effective plan limits.
type Throttle struct{}

func (Throttle) Handle(r *web.Request, next web.Next) *web.Response {
	svc := services.From(r)
	limit := svc.RateLimitOverride
	if limit <= 0 {
		user := models.CurrentUser(r)
		_, limits := svc.Licensing.LimitsFor(user, date.Now(r).UTC())
		limit = limits.RateLimitPerMinute
	}
	return middleware.ThrottlePerMinute(limit).WithBucket("translate").Handle(r, next)
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[TranslateInput]()
	if err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	user := models.CurrentUser(r)

	var (
		beforeMiss func(context.Context, int) error
		afterMiss  func(context.Context, int) error
	)
	if user != nil {
		beforeMiss = func(ctx context.Context, chars int) error {
			_, err := svc.Licensing.CheckQuota(ctx, user, chars)
			return err
		}
		afterMiss = func(ctx context.Context, chars int) error {
			return svc.Licensing.RecordUsage(ctx, user, chars)
		}
	}

	result, err := svc.Translation.TranslateWithQuota(r, form.Text, form.TargetLang, form.SourceLang, beforeMiss, afterMiss)
	if err != nil {
		if errors.Is(err, licensing.ErrQuotaExceeded) {
			return web.JSON(map[string]any{
				"success": false,
				"error": map[string]any{
					"code":    "quota_exceeded",
					"message": "Daily translation quota exceeded. Upgrade to Pro to continue.",
				},
			}).WithStatus(http.StatusForbidden)
		}

		slog.WarnContext(r, "Translation request failed", "error", err)
		return web.JSON(map[string]any{
			"success": false,
			"error": map[string]any{
				"code":    "upstream_unavailable",
				"message": "Translation service unavailable.",
			},
		}).WithStatus(http.StatusBadGateway)
	}

	return web.JSON(map[string]any{
		"success": true,
		"data":    result,
	})
}
