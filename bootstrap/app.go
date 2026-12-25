package bootstrap

import (
	"errors"
	"net/http"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/web"

	"app/commands"
	"app/database/migrations"
	"app/database/seeders"
	"app/routes"
	"app/services"
)

func Options() laravel.Options {
	var trustedProxies []string

	return laravel.Options{
		Configure: func(_ *config.Config, env *config.Env) {
			trustedProxies = parseTrustedProxies(env.String("TRUSTED_PROXIES", "127.0.0.1,::1"))
		},
		Routes: laravel.Routes{
			API:       routes.API,
			APIPrefix: "/api",
			Health:    "/up",
		},
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			if len(trustedProxies) > 0 {
				m.Proxies = trustedProxies
			}
		},
		Drivers:    []db.Driver{sqlite.Driver, postgres.Driver},
		Migrations: migrations.All,
		Seeders:    seeders.All,
		Commands:   commands.All,
		Services:   laravel.BuildServices(services.New),
		Errors: web.Errors{
			Render: renderAPIError,
		},
	}
}

func renderAPIError(r *web.Request, err error) *web.Response {
	if !strings.HasPrefix(r.URL.Path, "/api/") && !r.ExpectsJSON() {
		return nil
	}

	if invalid, ok := errors.AsType[*web.InputError](err); ok {
		return web.JSON(map[string]any{
			"success": false,
			"message": invalid.Error(),
			"errors":  invalid.Fields,
			"error": map[string]any{
				"code":    "validation_error",
				"message": invalid.Error(),
				"fields":  invalid.Fields,
			},
		}).WithStatus(http.StatusUnprocessableEntity)
	}

	status := web.StatusOf(err)
	code, message := errorMetaForStatus(status)
	return web.JSON(map[string]any{
		"success": false,
		"error": map[string]any{
			"code":    code,
			"message": message,
		},
	}).WithStatus(status)
}

func errorMetaForStatus(status int) (string, string) {
	switch status {
	case http.StatusUnauthorized:
		return "unauthenticated", "Authentication required."
	case http.StatusForbidden:
		return "forbidden", "Forbidden."
	case http.StatusNotFound:
		return "not_found", "Resource not found."
	case http.StatusTooManyRequests:
		return "rate_limited", "Too many requests. Please slow down."
	case http.StatusBadGateway:
		return "upstream_unavailable", "Upstream service unavailable."
	default:
		if status >= 400 && status < 500 {
			return "client_error", http.StatusText(status)
		}
		return "server_error", "Internal server error."
	}
}

func parseTrustedProxies(raw string) []string {
	if strings.EqualFold(strings.TrimSpace(raw), "none") {
		return nil
	}

	parts := strings.Split(raw, ",")
	proxies := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			proxies = append(proxies, trimmed)
		}
	}

	return proxies
}
