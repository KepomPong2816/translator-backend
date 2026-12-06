package translate

import (
	"log/slog"
	"net/http"

	"go.laravel.com/middleware"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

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

// Throttle applies the per-user translation rate limit configured in TRANSLATION_RATE_LIMIT.
type Throttle struct{}

func (Throttle) Handle(r *web.Request, next web.Next) *web.Response {
	limit := services.From(r).RateLimitPerMinute
	if limit <= 0 {
		limit = 60
	}
	return middleware.ThrottlePerMinute(limit).WithBucket("translate").Handle(r, next)
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[TranslateInput]()
	if err != nil {
		return web.Fail(err)
	}

	result, err := services.From(r).Translation.Translate(r, form.Text, form.TargetLang, form.SourceLang)
	if err != nil {
		slog.WarnContext(r, "Translation request failed", "error", err)
		return web.JSON(map[string]any{
			"success": false,
			"error": map[string]any{
				"message": "Translation service unavailable.",
			},
		}).WithStatus(http.StatusBadGateway)
	}

	return web.JSON(map[string]any{
		"success": true,
		"data":    result,
	})
}
