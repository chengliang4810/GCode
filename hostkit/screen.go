package hostkit

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gcode/internal/remote"
)

// OpenScreen requires a persistent screen grant for this paired device.
func (c *Client) OpenScreen() (string, error) {
	token, err := c.screen(remote.ScreenAction{Action: "open"}, 29*time.Second)
	return string(token), err
}

func (c *Client) Frame(session string) ([]byte, error) {
	return c.screen(remote.ScreenAction{Session: session, Action: "frame"}, 6*time.Second)
}

func (c *Client) Input(session, action string, x, y float64, text string) error {
	_, err := c.screen(remote.ScreenAction{Session: session, Action: action, X: x, Y: y, Text: text}, 3*time.Second)
	return err
}

func (c *Client) screen(action remote.ScreenAction, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(c.ctx, timeout)
	defer cancel()
	data, err := c.client.Screen(ctx, action)
	switch {
	case err == nil:
		return data, nil
	case errors.Is(err, remote.ErrScreenDisabled):
		return nil, fmt.Errorf("请在电脑「远程访问」中找到 %s，打开「远程桌面」开关。", c.DeviceID())
	case errors.Is(err, remote.ErrScreenBusy):
		return nil, errors.New("另一台设备正在使用远程桌面，请稍后重试。")
	case errors.Is(err, remote.ErrScreenEnded):
		return nil, errors.New("远程桌面会话已结束，请重新连接。")
	case errors.Is(err, remote.ErrScreenUnavailable):
		return nil, errors.New("这台电脑暂不支持远程桌面。")
	case errors.Is(err, remote.ErrUnauthorized):
		return nil, errors.New("配对已失效，请在电脑「远程访问」中重新配对。")
	case errors.Is(err, remote.ErrScope):
		return nil, errors.New("此设备没有控制电脑的权限。")
	case errors.Is(err, remote.ErrProtocol):
		return nil, errors.New("两端版本不匹配，请更新 GCode。")
	case action.Action == "open" || action.Action == "frame":
		return nil, errors.New("连接中断，请检查电脑和网络后重试。")
	default:
		return nil, errors.New("未能确认输入结果，请先核对电脑画面。")
	}
}
