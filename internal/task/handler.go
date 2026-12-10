package task

import (
	"errors"

	"github.com/gofiber/fiber/v2"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

func (h *Handler) Upload(c *fiber.Ctx) error {
	session := c.Get("X-Session-ID")
	if session == "" {
		return fiber.ErrUnauthorized
	}
	file, err := c.FormFile("file")
	if err != nil {
		return fiber.ErrBadRequest
	}
	f, err := file.Open()
	if err != nil {
		return fiber.ErrBadRequest
	}
	defer f.Close()
	t, err := h.service.Upload(c.UserContext(), session, file.Filename, f)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidSession):
			return fiber.ErrUnauthorized
		case errors.Is(err, ErrUploadInFlight):
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{
				"error": "This session already has an upload or task in progress.",
			})
		case errors.Is(err, ErrQueueFull):
			return fiber.ErrServiceUnavailable
		case errors.Is(err, fiber.ErrBadRequest):
			return fiber.ErrBadRequest
		default:
			return err
		}
	}
	return c.Status(fiber.StatusAccepted).JSON(t)
}

func (h *Handler) Get(c *fiber.Ctx) error {
	t, err := h.service.Get(c.UserContext(), c.Params("id"))
	if errors.Is(err, ErrNotFound) {
		return fiber.ErrNotFound
	}
	if err != nil {
		return err
	}
	return c.JSON(t)
}
