//go:build !linux && !darwin

package images

import "os"

func openImageFile(name string) (*os.File, error) { return os.Open(name) }
