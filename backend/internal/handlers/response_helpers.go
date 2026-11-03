package handlers

import (
	"errors"

	"github.com/labstack/echo/v4"
)

// errJSONWritten tells callers to stop after a JSON body was already sent.
// Echo skips its error renderer when the response is committed.
var errJSONWritten = errors.New("json_response_written")

func writeJSONDone(c echo.Context, status int, body map[string]any) error {
	if err := c.JSON(status, body); err != nil {
		return err
	}
	return errJSONWritten
}
