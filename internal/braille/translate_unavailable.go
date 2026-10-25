//go:build !brlapi || !cgo

package braille

import "errors"

func translate(string, string, int, bool) (string, []int, int, error) {
	return "", nil, 0, errors.New("contracted braille requires a helper built with -tags brlapi and liblouis")
}
