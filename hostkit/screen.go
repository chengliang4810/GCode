package hostkit

import (
	"context"
	"gcode/internal/remote"
	"time"
)

// OpenScreen requires a persistent screen grant for this paired device.
func (c *Client) OpenScreen() (string, error) {
	ctx, cancel := context.WithTimeout(c.ctx, 29*time.Second)
	defer cancel()
	token, err := c.client.Screen(ctx, remote.ScreenAction{Action: "open"})
	return string(token), err
}
func (c *Client) Frame(session string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(c.ctx, 6*time.Second)
	defer cancel()
	return c.client.Screen(ctx, remote.ScreenAction{Session: session, Action: "frame"})
}
func (c *Client) Input(session, action string, x, y float64, text string) error {
	ctx, cancel := context.WithTimeout(c.ctx, 3*time.Second)
	defer cancel()
	_, err := c.client.Screen(ctx, remote.ScreenAction{Session: session, Action: action, X: x, Y: y, Text: text})
	return err
}
