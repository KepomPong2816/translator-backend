package services

import (
	"context"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/translation"
)

// Services holds application-wide thread-safe dependencies built at startup.
type Services struct {
	Translation        *translation.Service
	RateLimitPerMinute int
}

// New constructs Services from the resolved environment configuration.
func New(env *config.Env, _ *laravel.App) Services {
	cacheTTL := time.Duration(env.Int("TRANSLATION_CACHE_TTL", 86400)) * time.Second
	timeout := time.Duration(env.Int("TRANSLATION_TIMEOUT", 10)) * time.Second
	rateLimit := env.Int("TRANSLATION_RATE_LIMIT", 60)
	if rateLimit <= 0 {
		rateLimit = 60
	}

	return Services{
		RateLimitPerMinute: rateLimit,
		Translation: translation.NewService(translation.Config{
			Provider:      env.String("TRANSLATION_PROVIDER", "mock"),
			CacheTTL:      cacheTTL,
			Timeout:       timeout,
			OpenAIAPIKey:  env.String("OPENAI_API_KEY", ""),
			OpenAIBaseURL: env.String("OPENAI_BASE_URL", "https://api.openai.com/v1"),
			OpenAIModel:   env.String("OPENAI_MODEL", "gpt-4o-mini"),
			DeepLAPIKey:   env.String("DEEPL_API_KEY", ""),
			DeepLBaseURL:  env.String("DEEPL_BASE_URL", "https://api-free.deepl.com/v2"),
		}),
	}
}

// From retrieves the application's Services from ctx.
func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
