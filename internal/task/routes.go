package task

import "github.com/gofiber/fiber/v2"

func RegisterRoutes(app *fiber.App, handler *Handler) {
	app.Get("/", func(c *fiber.Ctx) error {
		return c.SendFile("./web/index.html")
	})
	app.Post("/tasks/upload", handler.Upload)
	app.Get("/tasks/:id", handler.Get)
}
