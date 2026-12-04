package mobileupdate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"gcode/internal/githubaccess"
	"github.com/egoist/mygo"
)

const maxAPK = 256 << 20
const stagedAPK = "update.apk"

var (
	ErrInstallPermission = errors.New("Android installation permission is disabled")
	ErrInvalidAPK        = errors.New("Android update package is invalid")
)

func android() *mygo.NativePlugin { return mygo.Native("gcodeAndroidUpdate") }

func Download(ctx context.Context, address, version string) error {
	var dir string
	if err := android().Call(ctx, "directory", nil, &dir); err != nil {
		return err
	}
	return githubaccess.Download(ctx, address, func(resp *http.Response) error {
		if resp.ContentLength > maxAPK {
			return errors.New("APK exceeds its size limit")
		}
		file, err := os.CreateTemp(dir, "download-*.apk")
		if err != nil {
			return err
		}
		defer os.Remove(file.Name())
		n, copyErr := io.Copy(file, io.LimitReader(resp.Body, maxAPK+1))
		if err := errors.Join(copyErr, file.Close()); err != nil {
			return err
		}
		if n == 0 || n > maxAPK {
			return fmt.Errorf("invalid APK size: %d", n)
		}
		args := map[string]string{"file": filepath.Base(file.Name()), "version": version}
		if err := android().Call(ctx, "verify", args, nil); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return os.Rename(file.Name(), filepath.Join(dir, stagedAPK))
	})
}

func Install(ctx context.Context, version string) error {
	err := android().Call(ctx, "install", map[string]string{"version": version}, nil)
	var native *mygo.NativeError
	if errors.As(err, &native) {
		switch native.Code {
		case "InstallPermission":
			return ErrInstallPermission
		case "InvalidAPK":
			return ErrInvalidAPK
		}
	}
	return err
}
