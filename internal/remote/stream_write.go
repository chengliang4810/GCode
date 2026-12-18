package remote

import (
	"net/http"
	"time"
)

// writeAndFlushStream bounds one write, including sending buffered bytes to the
// client. Clear the deadline on success so idle streams can write again later.
func writeAndFlushStream(controller *http.ResponseController, timeout time.Duration, write func() error) error {
	_ = controller.SetWriteDeadline(time.Now().Add(timeout))
	if err := write(); err != nil {
		return err
	}
	if err := controller.Flush(); err != nil {
		return err
	}
	_ = controller.SetWriteDeadline(time.Time{})
	return nil
}
