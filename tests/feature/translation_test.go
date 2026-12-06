package feature_test

import (
	"testing"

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
	}).AssertUnauthorized()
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
		AssertInvalid("text", "target_lang")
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
	authed.PostJSON("/api/v1/translate", map[string]any{"text": "Three", "target_lang": "id"}).AssertTooManyRequests()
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
		AssertJSONPath("error.message", "Translation service unavailable.")
}

func TestHealthEndpointsReturnOK(t *testing.T) {
	client := tests.New(t)

	client.Get("/up").AssertOK()
	client.GetJSON("/api/v1/health").
		AssertOK().
		AssertExactJSON(map[string]any{
			"success": true,
			"data": map[string]any{
				"status": "ok",
			},
		})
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
		AssertJSONPath("error.message", "Translation service unavailable.")
}
