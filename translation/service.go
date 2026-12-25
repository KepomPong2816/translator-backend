package translation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/httpclient"
)

const gameDialogPromptTemplate = "You translate on-screen PC game and visual novel dialog from %s to %s. Keep character names natural and accurate, match the tone, and return only the translated text without quotes or commentary."

// Config holds translation provider and cache settings loaded from environment variables.
type Config struct {
	Provider          string
	FallbackProvider  string
	FallbackProviders []string
	CacheTTL          time.Duration
	Cooldown          time.Duration
	Timeout           time.Duration
	GoogleFreeBaseURL string
	LingvaBaseURLs    []string
	MyMemoryBaseURL   string
	MyMemoryEmail     string
	GeminiAPIKey      string
	GeminiBaseURL     string
	GeminiModel       string
	OpenAIAPIKey      string
	OpenAIBaseURL     string
	OpenAIModel       string
	DeepLAPIKey       string
	DeepLBaseURL      string
}

// Result matches the JSON payload expected by the desktop client.
type Result struct {
	OriginalText   string `json:"original_text"`
	TranslatedText string `json:"translated_text"`
	Cached         bool   `json:"cached"`
}

// Service proxies translation requests to keyless or optional AI providers
// with response caching, multi-provider fallback, and per-provider cooldowns.
type Service struct {
	cfg           Config
	mu            sync.Mutex
	cooldownUntil map[string]time.Time
}

// NewService constructs a translation Service with sane defaults.
func NewService(cfg Config) *Service {
	if strings.TrimSpace(cfg.Provider) == "" {
		cfg.Provider = "google_free"
	}
	if cfg.CacheTTL <= 0 {
		cfg.CacheTTL = 7 * 24 * time.Hour
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	if strings.TrimSpace(cfg.GoogleFreeBaseURL) == "" {
		cfg.GoogleFreeBaseURL = "https://translate.googleapis.com"
	}
	cfg.GoogleFreeBaseURL = strings.TrimRight(strings.TrimSpace(cfg.GoogleFreeBaseURL), "/")

	cleanedLingva := make([]string, 0, len(cfg.LingvaBaseURLs))
	for _, raw := range cfg.LingvaBaseURLs {
		trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
		if trimmed != "" {
			cleanedLingva = append(cleanedLingva, trimmed)
		}
	}
	if len(cleanedLingva) == 0 {
		cleanedLingva = []string{"https://lingva.ml", "https://lingva.lunar.icu"}
	}
	cfg.LingvaBaseURLs = cleanedLingva

	if strings.TrimSpace(cfg.MyMemoryBaseURL) == "" {
		cfg.MyMemoryBaseURL = "https://api.mymemory.translated.net"
	}
	cfg.MyMemoryBaseURL = strings.TrimRight(strings.TrimSpace(cfg.MyMemoryBaseURL), "/")
	cfg.MyMemoryEmail = strings.TrimSpace(cfg.MyMemoryEmail)

	if cfg.GeminiBaseURL == "" {
		cfg.GeminiBaseURL = "https://generativelanguage.googleapis.com/v1beta"
	}
	if cfg.GeminiModel == "" {
		cfg.GeminiModel = "gemini-2.5-flash-lite"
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
	return &Service{
		cfg:           cfg,
		cooldownUntil: make(map[string]time.Time),
	}
}

// Translate normalizes input, checks the cache, and calls the configured provider chain on a miss.
func (s *Service) Translate(ctx context.Context, sourceText, targetLang, sourceLang string) (Result, error) {
	return s.TranslateWithQuota(ctx, sourceText, targetLang, sourceLang, nil, nil)
}

// TranslateWithQuota checks cache first (cache hits are free). On a cache miss, beforeMiss runs
// before calling the provider chain, and afterMiss runs only on success.
func (s *Service) TranslateWithQuota(
	ctx context.Context,
	sourceText, targetLang, sourceLang string,
	beforeMiss func(context.Context, int) error,
	afterMiss func(context.Context, int) error,
) (Result, error) {
	normalizedText := strings.TrimSpace(sourceText)
	target := strings.ToLower(strings.TrimSpace(targetLang))
	source := "auto"
	if trimmed := strings.ToLower(strings.TrimSpace(sourceLang)); trimmed != "" {
		source = trimmed
	}

	sum := sha256.Sum256([]byte(normalizedText + "|" + target + "|" + source))
	cacheKey := "translation:" + hex.EncodeToString(sum[:])

	if cachedText, ok, err := cache.Get[string](ctx, cacheKey); err == nil && ok {
		return Result{
			OriginalText:   normalizedText,
			TranslatedText: cachedText,
			Cached:         true,
		}, nil
	}

	charCount := utf8.RuneCountInString(normalizedText)
	if beforeMiss != nil {
		if err := beforeMiss(ctx, charCount); err != nil {
			return Result{}, err
		}
	}

	translatedText, err := s.callWithFallback(ctx, normalizedText, target, source)
	if err != nil {
		return Result{}, err
	}

	_ = cache.Put(ctx, cacheKey, translatedText, s.cfg.CacheTTL)
	if afterMiss != nil {
		if err := afterMiss(ctx, charCount); err != nil {
			slog.WarnContext(ctx, "Failed to record translation usage", "error", err)
		}
	}

	return Result{
		OriginalText:   normalizedText,
		TranslatedText: translatedText,
		Cached:         false,
	}, nil
}

func (s *Service) providerChain() []string {
	seen := make(map[string]struct{}, 4)
	chain := make([]string, 0, 4)

	add := func(raw string) {
		for _, part := range strings.Split(raw, ",") {
			p := strings.ToLower(strings.TrimSpace(part))
			if p == "" {
				continue
			}
			if _, exists := seen[p]; exists {
				continue
			}
			seen[p] = struct{}{}
			chain = append(chain, p)
		}
	}

	add(s.cfg.Provider)
	for _, fb := range s.cfg.FallbackProviders {
		add(fb)
	}
	add(s.cfg.FallbackProvider)

	return chain
}

func (s *Service) isCooling(provider string, now time.Time) bool {
	if s.cfg.Cooldown <= 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	until, ok := s.cooldownUntil[provider]
	if !ok {
		return false
	}
	if !now.Before(until) {
		delete(s.cooldownUntil, provider)
		return false
	}
	return true
}

func (s *Service) markFailed(provider string, now time.Time) {
	if s.cfg.Cooldown <= 0 {
		return
	}
	s.mu.Lock()
	s.cooldownUntil[provider] = now.Add(s.cfg.Cooldown)
	s.mu.Unlock()
}

func (s *Service) clearCooldown(provider string) {
	s.mu.Lock()
	delete(s.cooldownUntil, provider)
	s.mu.Unlock()
}

func (s *Service) callWithFallback(ctx context.Context, text, targetLang, sourceLang string) (string, error) {
	chain := s.providerChain()
	if len(chain) == 0 {
		return "", errors.New("no translation provider configured")
	}

	now := date.Now(ctx)
	ready := make([]string, 0, len(chain))
	for _, p := range chain {
		if !s.isCooling(p, now) {
			ready = append(ready, p)
		}
	}
	// If every provider is cooling, try the full chain so the service can self-heal.
	candidates := ready
	if len(candidates) == 0 {
		candidates = chain
	}

	var errs []string
	for i, provider := range candidates {
		translated, err := s.callProvider(ctx, provider, text, targetLang, sourceLang)
		if err == nil {
			s.clearCooldown(provider)
			return translated, nil
		}

		if s.cfg.Cooldown > 0 {
			s.markFailed(provider, now)
		}
		errs = append(errs, fmt.Sprintf("%s: %v", provider, err))

		if i < len(candidates)-1 {
			slog.WarnContext(ctx, "Translation provider failed, trying next provider",
				"provider", provider,
				"next_provider", candidates[i+1],
				"cooldown", s.cfg.Cooldown,
				"error", err,
			)
		}
	}

	return "", fmt.Errorf("all translation providers failed (%s)", strings.Join(errs, "; "))
}

func (s *Service) callProvider(ctx context.Context, provider, text, targetLang, sourceLang string) (string, error) {
	switch provider {
	case "mock":
		return fmt.Sprintf("[%s] %s", targetLang, text), nil
	case "google_free":
		return s.translateViaGoogleFree(ctx, text, targetLang, sourceLang)
	case "lingva":
		return s.translateViaLingva(ctx, text, targetLang, sourceLang)
	case "mymemory":
		return s.translateViaMyMemory(ctx, text, targetLang, sourceLang)
	case "gemini":
		return s.translateViaGemini(ctx, text, targetLang, sourceLang)
	case "openai":
		return s.translateViaOpenAI(ctx, text, targetLang, sourceLang)
	case "deepl":
		return s.translateViaDeepL(ctx, text, targetLang, sourceLang)
	default:
		return "", fmt.Errorf("unsupported translation provider %q", provider)
	}
}

func (s *Service) translateViaGoogleFree(ctx context.Context, text, targetLang, sourceLang string) (string, error) {
	sl := sourceLang
	if sl == "" {
		sl = "auto"
	}
	endpoint := fmt.Sprintf(
		"%s/translate_a/single?client=gtx&sl=%s&tl=%s&dt=t&q=%s",
		s.cfg.GoogleFreeBaseURL,
		url.QueryEscape(sl),
		url.QueryEscape(targetLang),
		url.QueryEscape(text),
	)

	res, err := httpclient.Timeout(s.cfg.Timeout).
		AcceptJSON().
		Header("User-Agent", "Mozilla/5.0").
		Get(ctx, endpoint)
	if err != nil {
		return "", err
	}
	if res.Failed() {
		return "", fmt.Errorf("google_free request failed with status %d", res.Status)
	}

	var raw []any
	if err := json.Unmarshal(res.Body, &raw); err != nil {
		return "", fmt.Errorf("decode google_free response: %w", err)
	}
	if len(raw) == 0 {
		return "", errors.New("google_free returned empty payload")
	}

	segments, ok := raw[0].([]any)
	if !ok {
		return "", errors.New("google_free returned unexpected segment format")
	}

	var out strings.Builder
	for _, segItem := range segments {
		seg, ok := segItem.([]any)
		if !ok || len(seg) == 0 {
			continue
		}
		if part, ok := seg[0].(string); ok {
			out.WriteString(part)
		}
	}

	translated := strings.TrimSpace(out.String())
	if translated == "" {
		return "", errors.New("google_free returned an empty translation")
	}
	return translated, nil
}

type lingvaResponse struct {
	Translation string `json:"translation"`
}

func normalizeLingvaLang(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	if l == "" {
		return "auto"
	}
	switch l {
	case "zh-cn", "zh-tw", "zh-hans", "zh-hant":
		return "zh"
	default:
		return l
	}
}

func (s *Service) translateViaLingva(ctx context.Context, text, targetLang, sourceLang string) (string, error) {
	sl := normalizeLingvaLang(sourceLang)
	tl := normalizeLingvaLang(targetLang)
	escapedText := url.PathEscape(text)

	var lastErr error
	for _, base := range s.cfg.LingvaBaseURLs {
		endpoint := fmt.Sprintf("%s/api/v1/%s/%s/%s", base, url.PathEscape(sl), url.PathEscape(tl), escapedText)
		res, err := httpclient.Timeout(s.cfg.Timeout).
			AcceptJSON().
			Get(ctx, endpoint)
		if err != nil {
			lastErr = fmt.Errorf("mirror %s: %w", base, err)
			continue
		}
		if res.Failed() {
			lastErr = fmt.Errorf("mirror %s failed with status %d", base, res.Status)
			continue
		}

		decoded, err := res.JSON[lingvaResponse]()
		if err != nil {
			lastErr = fmt.Errorf("decode mirror %s: %w", base, err)
			continue
		}
		translated := strings.TrimSpace(decoded.Translation)
		if translated == "" {
			lastErr = fmt.Errorf("mirror %s returned empty translation", base)
			continue
		}
		return translated, nil
	}

	if lastErr == nil {
		lastErr = errors.New("no lingva mirrors configured")
	}
	return "", lastErr
}

type myMemoryResponse struct {
	ResponseData struct {
		TranslatedText string `json:"translatedText"`
	} `json:"responseData"`
	ResponseStatus  any    `json:"responseStatus"`
	ResponseDetails string `json:"responseDetails"`
}

func normalizeMyMemoryLang(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	if l == "zh" {
		return "zh-CN"
	}
	return l
}

// detectSourceLang infers a source language for MyMemory (which rejects "auto").
// Kana is checked before Han because Japanese text mixes Kanji with Hiragana/Katakana.
func detectSourceLang(text, targetLang string) string {
	hasHan := false
	for _, r := range text {
		switch {
		case (r >= 0x3040 && r <= 0x309F) || (r >= 0x30A0 && r <= 0x30FF):
			return "ja"
		case (r >= 0xAC00 && r <= 0xD7AF) || (r >= 0x1100 && r <= 0x11FF) || (r >= 0x3130 && r <= 0x318F):
			return "ko"
		case unicode.Is(unicode.Han, r):
			hasHan = true
		}
	}
	if hasHan {
		return "zh-CN"
	}
	if strings.EqualFold(strings.TrimSpace(targetLang), "en") {
		return "id"
	}
	return "en"
}

func parseMyMemoryStatus(raw any) int {
	switch v := raw.(type) {
	case float64:
		return int(v)
	case int:
		return v
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err == nil {
			return n
		}
	}
	return 0
}

func (s *Service) translateViaMyMemory(ctx context.Context, text, targetLang, sourceLang string) (string, error) {
	sl := normalizeMyMemoryLang(sourceLang)
	if sl == "" || sl == "auto" {
		sl = detectSourceLang(text, targetLang)
	}
	tl := normalizeMyMemoryLang(targetLang)

	params := url.Values{}
	params.Set("q", text)
	params.Set("langpair", sl+"|"+tl)
	if s.cfg.MyMemoryEmail != "" {
		params.Set("de", s.cfg.MyMemoryEmail)
	}

	endpoint := s.cfg.MyMemoryBaseURL + "/get?" + params.Encode()
	res, err := httpclient.Timeout(s.cfg.Timeout).
		AcceptJSON().
		Get(ctx, endpoint)
	if err != nil {
		return "", err
	}
	if res.Failed() {
		return "", fmt.Errorf("mymemory request failed with status %d", res.Status)
	}

	decoded, err := res.JSON[myMemoryResponse]()
	if err != nil {
		return "", fmt.Errorf("decode mymemory response: %w", err)
	}
	if status := parseMyMemoryStatus(decoded.ResponseStatus); status != 200 {
		detail := strings.TrimSpace(decoded.ResponseDetails)
		if detail == "" {
			detail = fmt.Sprintf("status %v", decoded.ResponseStatus)
		}
		return "", fmt.Errorf("mymemory error: %s", detail)
	}

	translated := strings.TrimSpace(decoded.ResponseData.TranslatedText)
	if translated == "" {
		return "", errors.New("mymemory returned an empty translation")
	}
	if strings.HasPrefix(strings.ToUpper(translated), "MYMEMORY WARNING") {
		return "", fmt.Errorf("mymemory warning: %s", translated)
	}
	return translated, nil
}

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
}

func (s *Service) translateViaGemini(ctx context.Context, text, targetLang, sourceLang string) (string, error) {
	if s.cfg.GeminiAPIKey == "" {
		return "", errors.New("Gemini API key is not configured")
	}

	baseURL := strings.TrimRight(s.cfg.GeminiBaseURL, "/")
	sourceHint := "auto-detected language"
	if sourceLang != "auto" {
		sourceHint = sourceLang
	}

	payload := map[string]any{
		"systemInstruction": map[string]any{
			"parts": []map[string]string{
				{"text": fmt.Sprintf(gameDialogPromptTemplate, sourceHint, targetLang)},
			},
		},
		"contents": []map[string]any{
			{
				"role":  "user",
				"parts": []map[string]string{{"text": text}},
			},
		},
		"generationConfig": map[string]any{
			"temperature": 0.1,
		},
	}

	endpoint := fmt.Sprintf("%s/models/%s:generateContent", baseURL, s.cfg.GeminiModel)
	res, err := httpclient.Timeout(s.cfg.Timeout).
		Header("x-goog-api-key", s.cfg.GeminiAPIKey).
		AcceptJSON().
		JSON(payload).
		Post(ctx, endpoint)
	if err != nil {
		return "", err
	}
	if res.Failed() {
		return "", fmt.Errorf("Gemini translation request failed with status %d", res.Status)
	}

	decoded, err := res.JSON[geminiResponse]()
	if err != nil {
		return "", fmt.Errorf("decode Gemini response: %w", err)
	}
	if len(decoded.Candidates) == 0 || len(decoded.Candidates[0].Content.Parts) == 0 {
		return "", errors.New("Gemini returned no translation candidates")
	}
	translated := strings.TrimSpace(decoded.Candidates[0].Content.Parts[0].Text)
	if translated == "" {
		return "", errors.New("Gemini returned an empty translation")
	}
	return translated, nil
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
				"content": fmt.Sprintf(gameDialogPromptTemplate, sourceHint, targetLang),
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
