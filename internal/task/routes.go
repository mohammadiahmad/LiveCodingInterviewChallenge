package task

import "github.com/gofiber/fiber/v2"

func RegisterRoutes(app *fiber.App, handler *Handler) {
	app.Post("/tasks/upload", handler.Upload)
	app.Get("/tasks/:id", handler.Get)
}
