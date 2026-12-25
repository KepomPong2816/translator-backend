package feature_test

import (
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	"app/apitokens"
	"app/database/factories"
	"app/tests"
)

func TestTranslateRequiresAuthentication(t *testing.T) {
	client := tests.New(t)

	client.PostJSON("/api/v1/translate", map[string]any{
		"text":        "Hello world",
		"target_lang": "id",
	}).AssertUnauthorized().
		AssertJSONPath("success", false).
		AssertJSONPath("error.code", "unauthenticated")
}

func TestTranslateValidatesInput(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).
		PostJSON("/api/v1/translate", map[string]any{
			"text":        "",
			"target_lang": "",
		}).
		AssertUnprocessable().
		AssertInvalid("text", "target_lang").
		AssertJSONPath("success", false).
		AssertJSONPath("error.code", "validation_error")
}

func TestTranslateCachesIdenticalTextAndTargetLang(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"TRANSLATION_PROVIDER": "openai",
		"OPENAI_API_KEY":       "test-secret-key",
		"OPENAI_BASE_URL":      "https://api.openai.com/v1",
	}))

	openai := httpclienttest.New(client).Respond(
		"api.openai.com/v1/chat/completions",
		httpclienttest.JSON(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": "Halo dunia"}},
			},
		}),
	)

	user := client.Create(factories.User)
	token, err := apitokens.Issue(client.Context(), user.ID, "desktop-client")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	client.WithToken(token).
		PostJSON("/api/v1/translate", map[string]any{
			"text":        "Hello world",
			"target_lang": "id",
		}).
		AssertOK().
		AssertExactJSON(map[string]any{
			"success": true,
			"data": map[string]any{
				"original_text":   "Hello world",
				"translated_text": "Halo dunia",
				"cached":          false,
			},
		})

	client.WithToken(token).
		PostJSON("/api/v1/translate", map[string]any{
			"text":        "Hello world",
			"target_lang": "id",
		}).
		AssertOK().
		AssertExactJSON(map[string]any{
			"success": true,
			"data": map[string]any{
				"original_text":   "Hello world",
				"translated_text": "Halo dunia",
				"cached":          true,
			},
		})

	openai.AssertSentCount(1)

	client.WithToken(token).
		PostJSON("/api/v1/translate", map[string]any{
			"text":        "Hello world",
			"target_lang": "es",
		}).
		AssertOK().
		AssertJSONPath("data.cached", false)

	openai.AssertSentCount(2)
}

func TestTranslateRateLimitsPerUser(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"TRANSLATION_PROVIDER":   "mock",
		"TRANSLATION_RATE_LIMIT": "2",
	}))

	user := client.Create(factories.User)
	token, err := apitokens.Issue(client.Context(), user.ID, "desktop-client")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	authed := client.WithToken(token)
	authed.PostJSON("/api/v1/translate", map[string]any{"text": "One", "target_lang": "id"}).AssertOK()
	authed.PostJSON("/api/v1/translate", map[string]any{"text": "Two", "target_lang": "id"}).AssertOK()
	authed.PostJSON("/api/v1/translate", map[string]any{"text": "Three", "target_lang": "id"}).
		AssertTooManyRequests().
		AssertJSONPath("success", false).
		AssertJSONPath("error.code", "rate_limited")
}

func TestTranslateReturns502WhenUpstreamFails(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"TRANSLATION_PROVIDER": "openai",
		"OPENAI_API_KEY":       "test-secret-key",
		"OPENAI_BASE_URL":      "https://api.openai.com/v1",
	}))

	httpclienttest.New(client).Respond(
		"api.openai.com/v1/chat/completions",
		httpclienttest.JSON(map[string]any{"error": "upstream down"}).WithStatus(500),
	)

	user := client.Create(factories.User)
	token, err := apitokens.Issue(client.Context(), user.ID, "desktop-client")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	client.WithToken(token).
		PostJSON("/api/v1/translate", map[string]any{
			"text":        "Hello world",
			"target_lang": "id",
		}).
		AssertStatus(502).
		AssertJSONPath("success", false).
		AssertJSONPath("error.code", "upstream_unavailable").
		AssertJSONPath("error.message", "Translation service unavailable.")
}

func TestTranslateWithGeminiProvider(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"TRANSLATION_PROVIDER": "gemini",
		"GEMINI_API_KEY":       "gem-secret",
		"GEMINI_BASE_URL":      "https://generativelanguage.googleapis.com/v1beta",
		"GEMINI_MODEL":         "gemini-2.5-flash-lite",
	}))

	gemini := httpclienttest.New(client).Respond(
		"generativelanguage.googleapis.com/v1beta/models/gemini-2.5-flash-lite:generateContent",
		httpclienttest.JSON(map[string]any{
			"candidates": []map[string]any{
				{
					"content": map[string]any{
						"parts": []map[string]any{
							{"text": "Selamat pagi!"},
						},
					},
				},
			},
		}),
	)

	user := client.Create(factories.User)
	token, err := apitokens.Issue(client.Context(), user.ID, "desktop-client")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	client.WithToken(token).
		PostJSON("/api/v1/translate", map[string]any{
			"text":        "Good morning!",
			"target_lang": "id",
			"source_lang": "en",
		}).
		AssertOK().
		AssertExactJSON(map[string]any{
			"success": true,
			"data": map[string]any{
				"original_text":   "Good morning!",
				"translated_text": "Selamat pagi!",
				"cached":          false,
			},
		})

	gemini.AssertSent(func(req *httpclienttest.Request) bool {
		return req.HasHeader("x-goog-api-key", "gem-secret")
	})
}

func TestTranslateFallsBackAutomaticallyWhenPrimaryFails(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"TRANSLATION_PROVIDER":          "gemini",
		"TRANSLATION_FALLBACK_PROVIDER": "openai",
		"GEMINI_API_KEY":                "gem-secret",
		"OPENAI_API_KEY":                "openai-secret",
	}))

	fake := httpclienttest.New(client).
		Respond("generativelanguage.googleapis.com/*", httpclienttest.Status(500)).
		Respond("api.openai.com/v1/chat/completions", httpclienttest.JSON(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": "Terjemahan fallback"}},
			},
		}))

	user := client.Create(factories.User)
	token, err := apitokens.Issue(client.Context(), user.ID, "desktop-client")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	client.WithToken(token).
		PostJSON("/api/v1/translate", map[string]any{
			"text":        "Fallback text",
			"target_lang": "id",
		}).
		AssertOK().
		AssertJSONPath("data.translated_text", "Terjemahan fallback").
		AssertJSONPath("data.cached", false)

	fake.AssertSentCount(2)
}

func TestDailyQuotaCountsOnlyCacheMisses(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"TRANSLATION_PROVIDER": "mock",
		"FREE_DAILY_REQUESTS":  "1",
		"FREE_DAILY_CHARS":     "1000",
	}))

	user := client.Create(factories.User)
	token, err := apitokens.Issue(client.Context(), user.ID, "desktop-client")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	authed := client.WithToken(token)

	// First request (cache miss) succeeds and consumes the 1 daily request.
	authed.PostJSON("/api/v1/translate", map[string]any{
		"text":        "First line",
		"target_lang": "id",
	}).AssertOK().AssertJSONPath("data.cached", false)

	// Repeated identical request (cache hit) succeeds without consuming quota.
	authed.PostJSON("/api/v1/translate", map[string]any{
		"text":        "First line",
		"target_lang": "id",
	}).AssertOK().AssertJSONPath("data.cached", true)

	// New distinct request (cache miss) is blocked with 403 quota_exceeded.
	authed.PostJSON("/api/v1/translate", map[string]any{
		"text":        "Second line",
		"target_lang": "id",
	}).AssertForbidden().
		AssertJSONPath("success", false).
		AssertJSONPath("error.code", "quota_exceeded")

	// Verify /auth/me reports 1/1 requests and 10 chars used.
	authed.GetJSON("/api/v1/auth/me").
		AssertOK().
		AssertJSONPath("data.usage.requests_used", 1).
		AssertJSONPath("data.usage.requests_limit", 1).
		AssertJSONPath("data.usage.characters_used", 10)
}

func TestHealthAndVersionAndUnifiedNotFound(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"CLIENT_LATEST_VERSION": "0.2.0",
		"CLIENT_DOWNLOAD_URL":   "https://example.com/releases/v0.2.0",
	}))

	client.Get("/up").AssertOK()
	client.GetJSON("/api/v1/health").
		AssertOK().
		AssertExactJSON(map[string]any{
			"success": true,
			"data": map[string]any{
				"status": "ok",
			},
		})

	client.GetJSON("/api/v1/version").
		AssertOK().
		AssertExactJSON(map[string]any{
			"success": true,
			"data": map[string]any{
				"api_version":           "1.0.0",
				"latest_client_version": "0.2.0",
				"download_url":          "https://example.com/releases/v0.2.0",
			},
		})

	client.GetJSON("/api/v1/does-not-exist").
		AssertNotFound().
		AssertJSONPath("success", false).
		AssertJSONPath("error.code", "not_found")
}

func TestTranslateWithDeepLProviderAndSourceLang(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"TRANSLATION_PROVIDER": "deepl",
		"DEEPL_API_KEY":        "deepl-secret",
		"DEEPL_BASE_URL":       "https://api-free.deepl.com/v2",
	}))

	deepl := httpclienttest.New(client).Respond(
		"api-free.deepl.com/v2/translate",
		httpclienttest.JSON(map[string]any{
			"translations": []map[string]any{
				{"text": "Halo dunia"},
			},
		}),
	)

	user := client.Create(factories.User)
	token, err := apitokens.Issue(client.Context(), user.ID, "desktop-client")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	client.WithToken(token).
		PostJSON("/api/v1/translate", map[string]any{
			"text":        "Hello world",
			"target_lang": "id",
			"source_lang": "en",
		}).
		AssertOK().
		AssertExactJSON(map[string]any{
			"success": true,
			"data": map[string]any{
				"original_text":   "Hello world",
				"translated_text": "Halo dunia",
				"cached":          false,
			},
		})

	deepl.AssertSent(func(req *httpclienttest.Request) bool {
		return req.HasHeader("Authorization", "DeepL-Auth-Key deepl-secret") &&
			req.Data()["target_lang"] == "ID" &&
			req.Data()["source_lang"] == "EN"
	})
}

func TestTranslateReturns502WhenAPIKeyMissing(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"TRANSLATION_PROVIDER": "openai",
		"OPENAI_API_KEY":       "",
	}))

	user := client.Create(factories.User)
	token, err := apitokens.Issue(client.Context(), user.ID, "desktop-client")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	client.WithToken(token).
		PostJSON("/api/v1/translate", map[string]any{
			"text":        "Hello world",
			"target_lang": "id",
		}).
		AssertStatus(502).
		AssertJSONPath("success", false).
		AssertJSONPath("error.code", "upstream_unavailable").
		AssertJSONPath("error.message", "Translation service unavailable.")
}

func TestTranslateWithGoogleFreeMultiSegmentAndCache(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"TRANSLATION_PROVIDER":           "google_free",
		"TRANSLATION_FALLBACK_PROVIDERS": "none",
	}))

	google := httpclienttest.New(client).Respond(
		"translate.googleapis.com/translate_a/single*",
		httpclienttest.JSON([]any{
			[]any{
				[]any{"Halo dunia. ", "Hello world. ", nil, nil, 10},
				[]any{"Apa kabar?", "How are you?", nil, nil, 10},
			},
			nil,
			"en",
		}),
	)

	user := client.Create(factories.User)
	token, err := apitokens.Issue(client.Context(), user.ID, "desktop-client")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	authed := client.WithToken(token)
	authed.PostJSON("/api/v1/translate", map[string]any{
		"text":        "Hello world. How are you?",
		"target_lang": "id",
	}).AssertOK().
		AssertExactJSON(map[string]any{
			"success": true,
			"data": map[string]any{
				"original_text":   "Hello world. How are you?",
				"translated_text": "Halo dunia. Apa kabar?",
				"cached":          false,
			},
		})

	authed.PostJSON("/api/v1/translate", map[string]any{
		"text":        "Hello world. How are you?",
		"target_lang": "id",
	}).AssertOK().
		AssertJSONPath("data.translated_text", "Halo dunia. Apa kabar?").
		AssertJSONPath("data.cached", true)

	google.AssertSentCount(1)
}

func TestTranslateKeylessFallbackGoogle429ToLingvaMultiMirror(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"TRANSLATION_PROVIDER":           "google_free",
		"TRANSLATION_FALLBACK_PROVIDERS": "lingva,mymemory",
		"LINGVA_BASE_URLS":               "https://lingva-1.test,https://lingva-2.test",
	}))

	fake := httpclienttest.New(client).
		Respond("translate.googleapis.com/*", httpclienttest.Status(429)).
		Respond("lingva-1.test/*", httpclienttest.Status(503)).
		Respond("lingva-2.test/api/v1/auto/id/*", httpclienttest.JSON(map[string]any{
			"translation": "Halo dari mirror 2",
		}))

	user := client.Create(factories.User)
	token, err := apitokens.Issue(client.Context(), user.ID, "desktop-client")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	client.WithToken(token).
		PostJSON("/api/v1/translate", map[string]any{
			"text":        "Hello from mirror",
			"target_lang": "id",
		}).
		AssertOK().
		AssertJSONPath("data.translated_text", "Halo dari mirror 2").
		AssertJSONPath("data.cached", false)

	fake.AssertSentCount(3)
}

func TestTranslateMyMemoryAutoDetectsScript(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"TRANSLATION_PROVIDER":           "mymemory",
		"TRANSLATION_FALLBACK_PROVIDERS": "",
		"MYMEMORY_EMAIL":                 "ops@example.com",
	}))

	var seenLangPairs []string
	var seenEmail string
	httpclienttest.New(client).Respond(
		"api.mymemory.translated.net/get*",
		httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
			parsed, err := url.Parse(req.URL)
			if err == nil {
				seenLangPairs = append(seenLangPairs, parsed.Query().Get("langpair"))
				seenEmail = parsed.Query().Get("de")
			}
			return httpclienttest.JSON(map[string]any{
				"responseData":   map[string]any{"translatedText": "Terjemahan sukses"},
				"responseStatus": 200,
			})
		}),
	)

	user := client.Create(factories.User)
	token, err := apitokens.Issue(client.Context(), user.ID, "desktop-client")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	authed := client.WithToken(token)
	cases := []struct {
		text string
		want string
	}{
		{"おはようございます", "ja|id"},
		{"안녕하세요", "ko|id"},
		{"你好世界", "zh-CN|id"},
	}

	for _, tc := range cases {
		authed.PostJSON("/api/v1/translate", map[string]any{
			"text":        tc.text,
			"target_lang": "id",
		}).AssertOK().
			AssertJSONPath("data.translated_text", "Terjemahan sukses")
	}

	if seenEmail != "ops@example.com" {
		t.Fatalf("expected MyMemory email ops@example.com, got %q", seenEmail)
	}
	if len(seenLangPairs) != len(cases) {
		t.Fatalf("expected %d MyMemory calls, got %d (%v)", len(cases), len(seenLangPairs), seenLangPairs)
	}
	for i, tc := range cases {
		if seenLangPairs[i] != tc.want {
			t.Fatalf("case %d (%q): expected langpair %q, got %q", i, tc.text, tc.want, seenLangPairs[i])
		}
	}
}

func TestTranslateCircuitBreakerCooldownSkipsFailedProviderAndRecovers(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"TRANSLATION_PROVIDER":           "google_free",
		"TRANSLATION_FALLBACK_PROVIDERS": "lingva",
		"TRANSLATION_COOLDOWN_SECONDS":   "60",
		"LINGVA_BASE_URLS":               "https://lingva.ml",
	}))

	var googleHits atomic.Int32
	var googleHealthy atomic.Bool
	var lingvaHits atomic.Int32

	httpclienttest.New(client).
		Respond("translate.googleapis.com/*", httpclienttest.AnswerFunc(func(_ *httpclienttest.Request) httpclienttest.Answer {
			googleHits.Add(1)
			if !googleHealthy.Load() {
				return httpclienttest.Status(429)
			}
			return httpclienttest.JSON([]any{
				[]any{
					[]any{"Baris 3", "Line 3"},
				},
			})
		})).
		Respond("lingva.ml/api/v1/*", httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
			n := lingvaHits.Add(1)
			label := "Baris 1"
			if strings.Contains(req.URL, "Line%202") || n == 2 {
				label = "Baris 2"
			}
			return httpclienttest.JSON(map[string]any{"translation": label})
		}))

	user := client.Create(factories.User)
	token, err := apitokens.Issue(client.Context(), user.ID, "desktop-client")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	authed := client.WithToken(token)

	// Call 1: google_free returns 429 -> enters 60s cooldown, falls back to lingva.
	authed.PostJSON("/api/v1/translate", map[string]any{
		"text":        "Line 1",
		"target_lang": "id",
	}).AssertOK().AssertJSONPath("data.translated_text", "Baris 1")

	if googleHits.Load() != 1 || lingvaHits.Load() != 1 {
		t.Fatalf("after call 1: expected google=1 lingva=1, got google=%d lingva=%d", googleHits.Load(), lingvaHits.Load())
	}

	// Call 2: within 60s cooldown -> google_free must be skipped completely.
	authed.PostJSON("/api/v1/translate", map[string]any{
		"text":        "Line 2",
		"target_lang": "id",
	}).AssertOK().AssertJSONPath("data.translated_text", "Baris 2")

	if googleHits.Load() != 1 || lingvaHits.Load() != 2 {
		t.Fatalf("after call 2: expected google=1 (skipped) lingva=2, got google=%d lingva=%d", googleHits.Load(), lingvaHits.Load())
	}

	// Travel past cooldown and restore google_free.
	client.Travel(61 * time.Second)
	googleHealthy.Store(true)

	authed.PostJSON("/api/v1/translate", map[string]any{
		"text":        "Line 3",
		"target_lang": "id",
	}).AssertOK().AssertJSONPath("data.translated_text", "Baris 3")

	if googleHits.Load() != 2 || lingvaHits.Load() != 2 {
		t.Fatalf("after call 3: expected google=2 (recovered) lingva=2, got google=%d lingva=%d", googleHits.Load(), lingvaHits.Load())
	}
}

func TestDefaultFreeQuotaIs300RequestsAnd75000Chars(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	token, err := apitokens.Issue(client.Context(), user.ID, "desktop-client")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	client.WithToken(token).
		GetJSON("/api/v1/auth/me").
		AssertOK().
		AssertJSONPath("data.usage.requests_limit", 300).
		AssertJSONPath("data.usage.characters_limit", 75000)
}
