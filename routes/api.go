package routes

import (
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/apitokens"
	authhandlers "app/handlers/auth"
	"app/handlers/license"
	"app/handlers/translate"
	"app/services"
)

func API(route *routing.Router, _ *config.Config) {
	v1 := route.Prefix("/v1")

	v1.Get("/health", func(r *web.Request) *web.Response {
		return web.JSON(map[string]any{
			"success": true,
			"data": map[string]any{
				"status": "ok",
			},
		})
	})

	v1.Get("/version", func(r *web.Request) *web.Response {
		svc := services.From(r)
		return web.JSON(map[string]any{
			"success": true,
			"data": map[string]any{
				"api_version":           "1.0.0",
				"latest_client_version": svc.ClientLatestVersion,
				"download_url":          svc.ClientDownloadURL,
			},
		})
	})

	v1.Post("/auth/register", authhandlers.Register).
		Middleware(middleware.ThrottlePerMinute(5).WithBucket("register"))
	v1.Post("/auth/login", authhandlers.Login).
		Middleware(middleware.ThrottlePerMinute(10).WithBucket("login"))

	authed := v1.Middleware(auth.Via(apitokens.User))

	authed.Get("/auth/me", authhandlers.Me).
		Middleware(middleware.ThrottlePerMinute(120).WithBucket("api"))
	authed.Post("/auth/logout", authhandlers.Logout).
		Middleware(middleware.ThrottlePerMinute(120).WithBucket("api"))

	authed.Post("/license/redeem", license.Redeem).
		Middleware(middleware.ThrottlePerMinute(10).WithBucket("license"))

	authed.Post("/translate", translate.Store).
		Middleware(translate.Throttle{})
}
