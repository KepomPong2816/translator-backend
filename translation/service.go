package translation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/httpclient"
)

// Config holds translation provider and cache settings loaded from environment variables.
type Config struct {
	Provider      string
	CacheTTL      time.Duration
	Timeout       time.Duration
	OpenAIAPIKey  string
	OpenAIBaseURL string
	OpenAIModel   string
	DeepLAPIKey   string
	DeepLBaseURL  string
}

// Result matches the JSON payload expected by the desktop client.
type Result struct {
	OriginalText   string `json:"original_text"`
	TranslatedText string `json:"translated_text"`
	Cached         bool   `json:"cached"`
}

// Service proxies translation requests to external providers with response caching.
type Service struct {
	cfg Config
}

// NewService constructs a translation Service with sane defaults.
func NewService(cfg Config) *Service {
	if cfg.Provider == "" {
		cfg.Provider = "mock"
	}
	if cfg.CacheTTL <= 0 {
		cfg.CacheTTL = 24 * time.Hour
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	if cfg.OpenAIBaseURL == "" {
		cfg.OpenAIBaseURL = "https://api.openai.com/v1"
	}
	if cfg.OpenAIModel == "" {
		cfg.OpenAIModel = "gpt-4o-mini"
	}
	if cfg.DeepLBaseURL == "" {
		cfg.DeepLBaseURL = "https://api-free.deepl.com/v2"
	}
	return &Service{cfg: cfg}
}

// Translate normalizes input, checks the Laravel Go cache keyed by SHA-256 of
// (source_text | target_lang | source_lang), and calls the configured provider on a miss.
func (s *Service) Translate(ctx context.Context, sourceText, targetLang, sourceLang string) (Result, error) {
	normalizedText := strings.TrimSpace(sourceText)
	target := strings.ToLower(strings.TrimSpace(targetLang))
	source := "auto"
	if trimmed := strings.ToLower(strings.TrimSpace(sourceLang)); trimmed != "" {
		source = trimmed
	}

	sum := sha256.Sum256([]byte(normalizedText + "|" + target + "|" + source))
	cacheKey := "translation:" + hex.EncodeToString(sum[:])

	cached := true
	translatedText, err := cache.Remember(ctx, cacheKey, s.cfg.CacheTTL, func(ctx context.Context) (string, error) {
		cached = false
		return s.callProvider(ctx, normalizedText, target, source)
	})
	if err != nil {
		return Result{}, err
	}

	return Result{
		OriginalText:   normalizedText,
		TranslatedText: translatedText,
		Cached:         cached,
	}, nil
}

func (s *Service) callProvider(ctx context.Context, text, targetLang, sourceLang string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(s.cfg.Provider)) {
	case "mock":
		return fmt.Sprintf("[%s] %s", targetLang, text), nil
	case "openai":
		return s.translateViaOpenAI(ctx, text, targetLang, sourceLang)
	case "deepl":
		return s.translateViaDeepL(ctx, text, targetLang, sourceLang)
	default:
		return "", fmt.Errorf("unsupported translation provider %q", s.cfg.Provider)
	}
}

type openAIResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

func (s *Service) translateViaOpenAI(ctx context.Context, text, targetLang, sourceLang string) (string, error) {
	if s.cfg.OpenAIAPIKey == "" {
		return "", errors.New("OpenAI API key is not configured")
	}

	baseURL := strings.TrimRight(s.cfg.OpenAIBaseURL, "/")
	sourceHint := "auto-detected language"
	if sourceLang != "auto" {
		sourceHint = sourceLang
	}

	payload := map[string]any{
		"model":       s.cfg.OpenAIModel,
		"temperature": 0.1,
		"messages": []map[string]string{
			{
				"role":    "system",
				"content": fmt.Sprintf("You translate on-screen dialog from %s to %s. Return only the translated text without quotes or commentary.", sourceHint, targetLang),
			},
			{
				"role":    "user",
				"content": text,
			},
		},
	}

	res, err := httpclient.Timeout(s.cfg.Timeout).
		Token(s.cfg.OpenAIAPIKey).
		AcceptJSON().
		JSON(payload).
		Post(ctx, baseURL+"/chat/completions")
	if err != nil {
		return "", err
	}
	if res.Failed() {
		return "", fmt.Errorf("OpenAI translation request failed with status %d", res.Status)
	}

	decoded, err := res.JSON[openAIResponse]()
	if err != nil {
		return "", fmt.Errorf("decode OpenAI response: %w", err)
	}
	if len(decoded.Choices) == 0 {
		return "", errors.New("OpenAI returned no choices")
	}
	translated := strings.TrimSpace(decoded.Choices[0].Message.Content)
	if translated == "" {
		return "", errors.New("OpenAI returned an empty translation")
	}
	return translated, nil
}

type deepLResponse struct {
	Translations []struct {
		Text string `json:"text"`
	} `json:"translations"`
}

func (s *Service) translateViaDeepL(ctx context.Context, text, targetLang, sourceLang string) (string, error) {
	if s.cfg.DeepLAPIKey == "" {
		return "", errors.New("DeepL API key is not configured")
	}

	baseURL := strings.TrimRight(s.cfg.DeepLBaseURL, "/")
	payload := map[string]any{
		"text":        []string{text},
		"target_lang": strings.ToUpper(targetLang),
	}
	if sourceLang != "auto" {
		payload["source_lang"] = strings.ToUpper(sourceLang)
	}

	res, err := httpclient.Timeout(s.cfg.Timeout).
		Header("Authorization", "DeepL-Auth-Key "+s.cfg.DeepLAPIKey).
		AcceptJSON().
		JSON(payload).
		Post(ctx, baseURL+"/translate")
	if err != nil {
		return "", err
	}
	if res.Failed() {
		return "", fmt.Errorf("DeepL translation request failed with status %d", res.Status)
	}

	decoded, err := res.JSON[deepLResponse]()
	if err != nil {
		return "", fmt.Errorf("decode DeepL response: %w", err)
	}
	if len(decoded.Translations) == 0 {
		return "", errors.New("DeepL returned no translations")
	}
	translated := strings.TrimSpace(decoded.Translations[0].Text)
	if translated == "" {
		return "", errors.New("DeepL returned an empty translation")
	}
	return translated, nil
}
