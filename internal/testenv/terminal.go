package testenv

import (
	"bytes"
	"context"
	"io"
)

func AwaitShell(ctx context.Context, stream io.ReadWriter) error {
	ready := make(chan error, 1)
	go func() {
		announced := false
		buf := make([]byte, 4096)
		var tail []byte
		for {
			n, err := stream.Read(buf)
			tail = append(tail, buf[:n]...)
			if !announced && bytes.Contains(tail, []byte(ShellPrompt())) {
				ready <- nil
				announced = true
			}
			if bytes.Contains(tail, []byte("\x1b[6n")) {
				_, _ = stream.Write([]byte("\x1b[1;1R"))
				tail = nil
			}
			if len(tail) > 32 {
				tail = tail[len(tail)-32:]
			}
			if err != nil {
				if !announced {
					ready <- err
				}
				return
			}
		}
	}()
	if err := InitializeShell(stream.Write); err != nil {
		return err
	}
	select {
	case err := <-ready:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
