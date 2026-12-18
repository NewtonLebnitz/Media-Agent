package picore

import (
	"encoding/base64"
	"errors"
	"fmt"
	"golang.org/x/term"
	"os"
)

func savedKey(string) ([]byte, error) { return nil, errors.New("DPAPI key files require Windows") }

func storeKey(path string, key []byte) error { return errScope }
func systemCopy(text string) error {
	if !term.IsTerminal(int(os.Stderr.Fd())) || len(text) > 74000 {
		return errScope
	}
	_, e := fmt.Fprintf(os.Stderr, "\x1b]52;c;%s\a", base64.StdEncoding.EncodeToString([]byte(text)))
	return e
}
