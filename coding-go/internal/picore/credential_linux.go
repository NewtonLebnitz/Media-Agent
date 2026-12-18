package picore

import "errors"

func savedKey(string) ([]byte, error) { return nil, errors.New("DPAPI key files require Windows") }
