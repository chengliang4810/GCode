package relay

// 中继的设备表是宿主 devices.json 的一份副件，进程启动时读一次。新设备经
// 配对流配好之后，那张表里还没有它——于是"刚配对就连接"会被自己的中继拒绝。
//
// 这里的登记表补上这一段：宿主在自己的已认证连接上把刚签发的设备令牌哈希
// 推过来，中继据此放行，直到进程结束。中继仍然没有 token 明文、也无法伪造
// token——它只拿到 sha256，和 devices.json 里存的东西是同一形状。
//
// 只在内存里：中继重启后需要运维按 docs/relay.md §2 同步设备表并重启，这与
// 原有约束一致，没有新增持久化路径。

import (
	"sync"
	"time"

	"gcode/internal/remote"
)

const (
	// maxAnnouncedDevices bounds the in-memory table: a host can announce at
	// most as many devices as its own table accepts, and a bug that announces in
	// a loop cannot grow the relay without bound.
	maxAnnouncedDevices = 64
	// pairedCatchUp is how long an unknown token may wait for an announcement
	// that is already on its way. The host announces before it answers the
	// pairing exchange, but that frame and the device's next connection travel on
	// different connections, so a small window is the honest answer to the race.
	pairedCatchUp = 2 * time.Second
	// pairedPoll is how often the catch-up window re-checks the table.
	pairedPoll = 25 * time.Millisecond
	// pairedSettle is how long after an announcement the catch-up window stays
	// open. Outside it an unknown token is refused immediately, so an ordinary
	// wrong credential does not pay for a race that cannot be happening.
	pairedSettle = 60 * time.Second
)

// pairedRegistry holds the credentials a host announced over its authenticated
// connection. It is keyed by the same hash the device table stores.
type pairedRegistry struct {
	mu      sync.Mutex
	devices map[string]remote.Device
	// lastAdd is when a device was last announced; pairedAt is when a pairing
	// stream was last opened. The second one matters because the announcement
	// and the device's first authenticated connection race: the stream opening
	// is the earliest moment that race can start.
	lastAdd  time.Time
	pairedAt time.Time
	now      func() time.Time
}

func newPairedRegistry() *pairedRegistry {
	return &pairedRegistry{devices: make(map[string]remote.Device), now: time.Now}
}

// add records one announced device. A full table drops the oldest entries rather
// than refusing the newest: the most recent pairing is the one a person is
// waiting on.
func (r *pairedRegistry) add(device remote.Device, tokenHash string) {
	if tokenHash == "" || device.ID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.devices) >= maxAnnouncedDevices {
		// The map has no ordering, so a full table clears instead of guessing:
		// announced entries are a convenience for the moment right after
		// pairing, and the copied device table remains the durable authority.
		r.devices = make(map[string]remote.Device)
	}
	r.devices[tokenHash] = device
	r.lastAdd = r.now()
}

// lookup resolves a token by its hash without talking to the device table.
func (r *pairedRegistry) lookup(tokenHash string) (remote.Device, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	device, ok := r.devices[tokenHash]
	return device, ok
}

// notePairing records that a pairing stream just opened. The device's first
// authenticated connection can arrive before the announcement does, so the
// catch-up window has to start at the stream, not at the announcement.
func (r *pairedRegistry) notePairing() {
	r.mu.Lock()
	r.pairedAt = r.now()
	r.mu.Unlock()
}

// warm reports whether a pairing happened recently enough that an announcement
// might still be in flight. Outside that window an unknown credential is simply
// unknown, and is refused without waiting.
func (r *pairedRegistry) warm() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	if !r.lastAdd.IsZero() && now.Sub(r.lastAdd) < pairedSettle {
		return true
	}
	return !r.pairedAt.IsZero() && now.Sub(r.pairedAt) < pairedSettle
}
