package main

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
)

const xerjVersion = "1.0.0-rc.105"

func xerjAsset() (string, string, error) {
	arch := runtime.GOARCH
	if arch != "amd64" && arch != "arm64" {
		return "", "", errors.New("XERJ currently supports amd64 and arm64")
	}
	if arch == "amd64" {
		arch = "x86_64"
	} else {
		arch = "aarch64"
	}
	switch runtime.GOOS {
	case "linux":
		return fmt.Sprintf("xerj-%s-%s-unknown-linux-musl.tar.gz", xerjVersion, arch), "tar.gz", nil
	case "darwin":
		return fmt.Sprintf("xerj-%s-%s-apple-darwin.tar.gz", xerjVersion, arch), "tar.gz", nil
	case "windows":
		return fmt.Sprintf("xerj-%s-%s-pc-windows-msvc.zip", xerjVersion, arch), "zip", nil
	default:
		return "", "", errors.New("XERJ is unavailable on this operating system")
	}
}

func xerjBinarySHA256(asset string) string {
	return map[string]string{
		"aarch64-apple-darwin.tar.gz":       "2eb5834b859bdbeef39122f53a260007ec60f444927deddfd0dd7f6451d4ce15",
		"x86_64-apple-darwin.tar.gz":        "333563556786272f14763255f2db70f6cac19763205e362397ae2e688ecec1e9",
		"aarch64-pc-windows-msvc.zip":       "549b5b6d268c12f595c0b7fda65f291e2500144382e8dc508b33bc51f25ea46d",
		"x86_64-pc-windows-msvc.zip":        "f478ac4d7b2f10602445d987ddd20ab1451edb80d36e732068dc533f5e3b86ca",
		"aarch64-unknown-linux-musl.tar.gz": "691f1bab98cf35ecca1ccc658cec81ffc195e6bb7c363c92c38c11d0bea6c027",
		"x86_64-unknown-linux-musl.tar.gz":  "52917124e506d9d25eaa0d8386c094f18a599fdd29a17b8c7c0bb2dd9ba21144",
	}[strings.TrimPrefix(asset, "xerj-"+xerjVersion+"-")]
}
