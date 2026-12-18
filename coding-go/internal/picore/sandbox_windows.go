package picore

import (
	"context"
	"errors"
)

func sandbox(context.Context, string, files, string) (Check, error) {
	return Check{}, errors.New("Go commands require Linux with an available bubblewrap sandbox; no command ran")
}
