// Package mobilekeepalive holds the phone's standing connection to a host:
// the Android foreground service that keeps the process out of the bucket
// Android freezes in the background, and the battery-optimisation request that
// keeps a vendor ROM from ending it anyway.
//
// It exists because a paired host's event stream is the only way a finished
// task reaches the phone. Android stops the stream of an app that has been in
// the background long enough unless a foreground service says that the app is
// doing something the user asked for, and such a service must show a
// notification that cannot be swiped away. That notification is the cost of
// the connection, not a message: the messages are the run notices the phone
// posts when a task settles.
package mobilekeepalive

import (
	"context"
	"errors"

	"github.com/egoist/mygo"
)

// ErrBackgroundStart is the refusal of Android 12 and later: a foreground
// service may only start while the app is showing.
var ErrBackgroundStart = errors.New("the app must be on screen to keep the connection in the background")

// ErrNotAllowed is the system refusing the foreground service outright, such
// as when the app is restricted from running in the background by the device's
// administrator.
var ErrNotAllowed = errors.New("the system does not allow background connections")

// Labels are the words the standing notification shows. They reach the phone
// already translated: the notification is drawn by the system, which never asks
// the app for a language again.
type Labels struct {
	Title string
	Body  string
}

// Status is what the phone's settings screen tells the person.
type Status struct {
	// Running is whether the foreground service holds the connection.
	Running bool `json:"running"`
	// IgnoringBatteryOptimizations is whether the app is on the list the
	// system lets run in the background without restriction.
	IgnoringBatteryOptimizations bool `json:"ignoringBatteryOptimizations"`
	// Notifications is whether the app may post notifications at all, which
	// the standing notification needs as much as a run notice does.
	Notifications bool `json:"notifications"`
}

func plugin() *mygo.NativePlugin { return mygo.Native("gcodeKeepalive") }

// Supported reports whether this build has the native side, which it does on
// Android only: the phone client's other platforms do not freeze it.
func Supported() bool { return plugin().Available() }

// Start asks for the standing connection and updates its notification. Calling
// it while the service already runs only replaces the words, so a connection
// that changes hosts does not churn the notification.
func Start(ctx context.Context, labels Labels) error {
	var reply struct{}
	err := plugin().Call(ctx, "start", map[string]string{"title": labels.Title, "body": labels.Body}, &reply)
	var native *mygo.NativeError
	if errors.As(err, &native) {
		switch native.Code {
		case "BackgroundStart":
			return ErrBackgroundStart
		case "NotAllowed":
			return ErrNotAllowed
		}
	}
	return err
}

// Update rewrites the standing notification of a running service.
func Update(ctx context.Context, labels Labels) {
	_ = plugin().Call(ctx, "update", map[string]string{"title": labels.Title, "body": labels.Body}, nil)
}

// Stop ends the service and takes its notification away. It is safe to call
// when nothing runs.
func Stop(ctx context.Context) { _ = plugin().Call(ctx, "stop", nil, nil) }

// Read reports what the settings screen shows.
func Read(ctx context.Context) (Status, error) {
	var status Status
	err := plugin().Call(ctx, "status", nil, &status)
	return status, err
}

// RequestBatteryOptimizationException asks the system to leave the app alone in
// the background. It returns whether the app is exempt, which is false while
// the person still has to answer the question the system asks.
func RequestBatteryOptimizationException(ctx context.Context) (bool, error) {
	var reply struct {
		IgnoringBatteryOptimizations bool `json:"ignoringBatteryOptimizations"`
	}
	err := plugin().Call(ctx, "requestBatteryOptimization", nil, &reply)
	return reply.IgnoringBatteryOptimizations, err
}

// OpenNotificationSettings opens the system's page for this app's notifications.
func OpenNotificationSettings(ctx context.Context) error {
	return plugin().Call(ctx, "openNotificationSettings", nil, nil)
}
