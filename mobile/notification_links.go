package main

import (
	"context"
	"gcode/internal/contracts"
	"gcode/internal/relaydial"
	"time"

	"gcode/internal/remote"
)

// Notification links stay unscoped and follow pairings, independently of the
// device and conversation the user is viewing.
type notificationLink struct {
	token    string
	password string
	cancel   context.CancelFunc
}

func (a *app) syncNotificationLinks() {
	n := &a.notifications
	if n.links == nil {
		return
	}
	for address, listener := range n.links {
		host, paired := a.bindings.get(address)
		target, _ := contracts.ParseTarget(address)
		if !paired || host.Token != listener.token || a.bindings.RelayPasswords[target.RelayURL] != listener.password {
			delete(n.links, address)
			listener.cancel()
		}
	}
	for _, host := range a.bindings.Hosts {
		if n.links[host.Host] != nil || host.Token == "" {
			continue
		}
		target, err := contracts.ParseTarget(host.Host)
		if err != nil {
			continue
		}
		target.RelayPassword = a.bindings.RelayPasswords[target.RelayURL]
		ctx, cancel := context.WithCancel(n.ctx)
		listener := &notificationLink{token: host.Token, password: target.RelayPassword, cancel: cancel}
		n.links[host.Host] = listener
		window := a.win
		go listener.watch(ctx, target, func(items []runNotice) {
			window.Update(func() {
				if ctx.Err() == nil && n.links[host.Host] == listener {
					a.receiveDeviceRunNotices(host.Host, items)
				}
			})
		})
	}
}

func (n *notificationLink) watch(ctx context.Context, target contracts.Target, deliver func([]runNotice)) {
	delay := time.Second
	for ctx.Err() == nil {
		l := newLink()
		lost := make(chan struct{}, 1)
		l.runNotices = deliver
		l.onChanged(func() {
			l.mu.Lock()
			ended := l.phase == phaseLost && l.client == nil
			l.mu.Unlock()
			if ended {
				select {
				case lost <- struct{}{}:
				default:
				}
			}
		})
		initial, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := l.connectVia(initial, ctx, target.Raw, func() (*remote.Client, error) {
			return relaydial.NewClient(target, n.token)
		}, nil)
		cancel()
		if err == nil {
			delay = time.Second
			select {
			case <-ctx.Done():
			case <-lost:
			}
		}
		l.stop()
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		delay = min(delay*2, 30*time.Second)
	}
}
