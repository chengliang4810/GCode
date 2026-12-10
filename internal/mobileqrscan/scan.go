package mobileqrscan

import (
	"context"
	"errors"

	"github.com/egoist/mygo"
)

type Labels struct {
	Title       string `json:"title"`
	Hint        string `json:"hint"`
	Cancel      string `json:"cancel"`
	Photo       string `json:"photo"`
	PhotoError  string `json:"photoError"`
	PickerError string `json:"pickerError"`
	CameraError string `json:"cameraError"`
}

var ErrPermission = errors.New("camera access is denied")

// Scan opens the platform's live scanner. Closing it without a result returns
// an empty string. The native plugin returns only decoded invitation text.
func Scan(ctx context.Context, labels Labels) (string, error) {
	var result struct {
		Link string `json:"link"`
	}
	err := mygo.Native("gcodePairQR").Call(ctx, "scan", labels, &result)
	var native *mygo.NativeError
	if errors.As(err, &native) && native.Code == "CameraPermission" {
		return "", ErrPermission
	}
	return result.Link, err
}
