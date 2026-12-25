package services

import (
	"context"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/licensing"
	"app/translation"
)

// Services holds application-wide thread-safe dependencies built at startup.
type Services struct {
	Translation         *translation.Service
	Licensing           *licensing.Service
	TokenTTL            time.Duration
	RateLimitOverride   int
	ClientLatestVersion string
	ClientDownloadURL   string
}

// New constructs Services from the resolved environment configuration.
func New(env *config.Env, _ *laravel.App) Services {
	cacheTTL := time.Duration(env.Int("TRANSLATION_CACHE_TTL", 604800)) * time.Second
	timeout := time.Duration(env.Int("TRANSLATION_TIMEOUT", 10)) * time.Second
	cooldownSec := env.Int("TRANSLATION_COOLDOWN_SECONDS", 60)
	if cooldownSec < 0 {
		cooldownSec = 0
	}
	tokenTTLDays := env.Int("TOKEN_TTL_DAYS", 30)
	var tokenTTL time.Duration
	if tokenTTLDays > 0 {
		tokenTTL = time.Duration(tokenTTLDays) * 24 * time.Hour
	}

	provider := env.String("TRANSLATION_PROVIDER", "google_free")
	defaultFallbacks := ""
	if strings.EqualFold(strings.TrimSpace(provider), "google_free") {
		defaultFallbacks = "lingva,mymemory"
	}
	fallbackProvidersRaw := env.String("TRANSLATION_FALLBACK_PROVIDERS", defaultFallbacks)
	if strings.EqualFold(strings.TrimSpace(fallbackProvidersRaw), "none") {
		fallbackProvidersRaw = ""
	}

	return Services{
		TokenTTL:            tokenTTL,
		RateLimitOverride:   env.Int("TRANSLATION_RATE_LIMIT", 0),
		ClientLatestVersion: env.String("CLIENT_LATEST_VERSION", "0.1.0"),
		ClientDownloadURL:   env.String("CLIENT_DOWNLOAD_URL", ""),
		Licensing: licensing.NewService(licensing.Config{
			Free: licensing.PlanLimits{
				MaxDevices:         env.Int("FREE_MAX_DEVICES", 1),
				DailyRequests:      env.Int("FREE_DAILY_REQUESTS", 300),
				DailyCharacters:    env.Int("FREE_DAILY_CHARS", 75000),
				RateLimitPerMinute: env.Int("FREE_RATE_LIMIT", 30),
			},
			Pro: licensing.PlanLimits{
				MaxDevices:         env.Int("PRO_MAX_DEVICES", 3),
				DailyRequests:      env.Int("PRO_DAILY_REQUESTS", 5000),
				DailyCharacters:    env.Int("PRO_DAILY_CHARS", 1000000),
				RateLimitPerMinute: env.Int("PRO_RATE_LIMIT", 120),
			},
		}),
		Translation: translation.NewService(translation.Config{
			Provider:          provider,
			FallbackProviders: splitCSV(fallbackProvidersRaw),
			FallbackProvider:  env.String("TRANSLATION_FALLBACK_PROVIDER", ""),
			CacheTTL:          cacheTTL,
			Cooldown:          time.Duration(cooldownSec) * time.Second,
			Timeout:           timeout,
			GoogleFreeBaseURL: env.String("GOOGLE_FREE_BASE_URL", "https://translate.googleapis.com"),
			LingvaBaseURLs:    splitCSV(env.String("LINGVA_BASE_URLS", "https://lingva.ml,https://lingva.lunar.icu")),
			MyMemoryBaseURL:   env.String("MYMEMORY_BASE_URL", "https://api.mymemory.translated.net"),
			MyMemoryEmail:     env.String("MYMEMORY_EMAIL", ""),
			GeminiAPIKey:      env.String("GEMINI_API_KEY", ""),
			GeminiBaseURL:     env.String("GEMINI_BASE_URL", "https://generativelanguage.googleapis.com/v1beta"),
			GeminiModel:       env.String("GEMINI_MODEL", "gemini-2.5-flash-lite"),
			OpenAIAPIKey:      env.String("OPENAI_API_KEY", ""),
			OpenAIBaseURL:     env.String("OPENAI_BASE_URL", "https://api.openai.com/v1"),
			OpenAIModel:       env.String("OPENAI_MODEL", "gpt-4o-mini"),
			DeepLAPIKey:       env.String("DEEPL_API_KEY", ""),
			DeepLBaseURL:      env.String("DEEPL_BASE_URL", "https://api-free.deepl.com/v2"),
		}),
	}
}

// From retrieves the application's Services from ctx.
func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
