package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func extractTarGz(data []byte, destination string, stripRoot bool) error {
	return extractTarGzReader(bytes.NewReader(data), destination, stripRoot)
}

func extractTarGzReader(reader io.Reader, destination string, stripRoot bool) error {
	gz, err := gzip.NewReader(reader)
	if err != nil {
		return errors.New("invalid XERJ archive")
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return errors.New("invalid XERJ archive")
		}
		name := filepath.Clean(filepath.FromSlash(h.Name))
		if filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) {
			return errors.New("unsafe path in XERJ archive")
		}
		if stripRoot {
			parts := strings.SplitN(name, string(filepath.Separator), 2)
			if len(parts) == 2 {
				name = parts[1]
			} else {
				name = "."
			}
		} else if parts := strings.Split(name, string(filepath.Separator)); len(parts) > 1 {
			name = filepath.Join(parts[1:]...)
		}
		if name == "." || name == "" {
			continue
		}
		if filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) {
			return errors.New("unsafe path in XERJ archive")
		}
		target := filepath.Join(destination, name)
		if h.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(target, 0700); err != nil {
				return err
			}
			continue
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if h.Size < 0 || h.Size > 500<<20 {
			return errors.New("XERJ archive entry is too large")
		}
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		f, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, copyErr := io.CopyN(f, tr, h.Size)
		closeErr := f.Close()
		if copyErr != nil || closeErr != nil {
			return errors.New("cannot extract XERJ archive")
		}
		if strings.EqualFold(filepath.Base(target), "xerj") {
			_ = os.Chmod(target, 0700)
		}
	}
	return nil
}

func extractZip(data []byte, destination string) error {
	return extractZipReader(bytes.NewReader(data), int64(len(data)), destination, true)
}

func extractZipReader(reader io.ReaderAt, size int64, destination string, stripRoot bool) error {
	r, err := zip.NewReader(reader, size)
	if err != nil {
		return errors.New("invalid XERJ archive")
	}
	for _, f := range r.File {
		name := filepath.Clean(filepath.FromSlash(f.Name))
		if strings.HasPrefix(name, "..") || filepath.IsAbs(name) {
			return errors.New("unsafe path in XERJ archive")
		}
		if stripRoot {
			parts := strings.SplitN(name, string(filepath.Separator), 2)
			if len(parts) == 2 {
				name = parts[1]
			} else {
				name = "."
			}
		}
		if name == "." || name == "" {
			continue
		}
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		target := filepath.Join(destination, name)
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		src, err := f.Open()
		if err != nil {
			return err
		}
		dst, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if err != nil {
			src.Close()
			return err
		}
		_, copyErr := io.Copy(dst, io.LimitReader(src, 500<<20))
		src.Close()
		closeErr := dst.Close()
		if copyErr != nil || closeErr != nil {
			return errors.New("cannot extract XERJ archive")
		}
		if strings.EqualFold(filepath.Base(target), "xerj.exe") {
			_ = os.Chmod(target, 0700)
		}
	}
	return nil
}
