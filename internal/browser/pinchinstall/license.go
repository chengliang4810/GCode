package pinchinstall

import (
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"os"
	"runtime"
)

const licenseName = "LICENSE-MIT"

//go:embed LICENSE-MIT
var license string

func installLicense(ctx context.Context, root *os.Root) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := root.Lstat(licenseName)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("invalid pinchtab license entry")
		}
		if info.Size() == int64(len(license)) && (runtime.GOOS == "windows" || info.Mode().Perm() == 0600) {
			data, err := root.ReadFile(licenseName)
			if err != nil {
				return err
			}
			if string(data) == license {
				return nil
			}
		}
	}
	temp := ".license-" + rand.Text()
	file, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(temp)
	if _, err = file.WriteString(license); err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return root.Rename(temp, licenseName)
}
