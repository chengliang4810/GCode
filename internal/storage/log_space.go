package storage

import (
	"sync"
	"time"

	"gcode/internal/diagnostics"
)

const (
	limitLogSpace  = 1 << 30
	pauseLogSpace  = 256 << 20
	resumeLogSpace = 512 << 20
	logSpaceRetry  = 30 * time.Second
)

type logVolume struct {
	mu          sync.Mutex
	state       diagnostics.DiskState
	probeFailed bool
	writer      sync.Mutex
	available   uint64
	nextProbe   time.Time
	retryAfter  time.Time
	logBytes    int64
	newFiles    int
	captures    sync.Mutex
	files       sync.Mutex
}

func (s *Store) logVolume(id string) *logVolume {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.logVolumes[id]
	if v == nil {
		v = &logVolume{}
		s.logVolumes[id] = v
	}
	return v
}

// ReclaimLogSpace checks the session and index volumes as well as the active
// root. A full configuration disk need not be the disk holding the session.
func (s *Store) ReclaimLogSpace(rootID string) {
	if rootID != "" {
		s.logVolume(rootID)
	}
	for _, root := range s.Roots() {
		if root.Directory == s.ConfigDirectory() {
			s.logVolume(root.ID)
			break
		}
	}
	s.requestLogMaintenance()
}

func (s *Store) requestLogMaintenance() {
	select {
	case s.logMaintenance <- struct{}{}:
	default:
	}
}

func diskState(previous diagnostics.DiskState, free uint64) diagnostics.DiskState {
	switch {
	case free <= pauseLogSpace || previous == diagnostics.DiskPaused && free < resumeLogSpace:
		return diagnostics.DiskPaused
	case free < limitLogSpace:
		return diagnostics.DiskLimited
	default:
		return diagnostics.DiskNormal
	}
}

// Small log lines share a short-lived reading. Charge writes against it and
// check the volume again before a large write or a complete model capture.
func (s *Store) checkLogSpace(v *logVolume, path string, size int, force bool) diagnostics.DiskState {
	v.mu.Lock()
	defer v.mu.Unlock()
	now := time.Now()
	if now.Before(v.retryAfter) {
		return diagnostics.DiskPaused
	}
	previous := v.available
	if force || !now.Before(v.nextProbe) || size >= 1<<20 {
		free, err := availableLogBytes(path)
		v.nextProbe = now.Add(2 * time.Second)
		if err != nil {
			v.probeFailed = true
			return diagnostics.DiskUnknown
		}
		v.probeFailed = false
		v.available = free
	} else if v.probeFailed {
		return diagnostics.DiskUnknown
	}
	remaining := v.available - min(v.available, uint64(size))
	state := diskState(v.state, remaining)
	if (state == diagnostics.DiskLimited || state == diagnostics.DiskPaused) && (state != v.state || previous >= resumeLogSpace && remaining < resumeLogSpace) {
		s.requestLogMaintenance()
	}
	v.state = state
	if state != diagnostics.DiskPaused {
		v.available = remaining
	}
	return state
}

func (s *Store) logWriteError(v *logVolume, err error) error {
	if err == nil || !IsDiskFull(err) {
		return err
	}
	v.mu.Lock()
	v.state = diagnostics.DiskPaused
	v.retryAfter = time.Now().Add(logSpaceRetry)
	v.nextProbe = v.retryAfter
	v.mu.Unlock()
	s.requestLogMaintenance()
	return diagnostics.ErrLogSpace
}

func canLog(state diagnostics.DiskState) bool {
	return state == diagnostics.DiskNormal || state == diagnostics.DiskLimited
}

func (s *Store) LogDiskState() diagnostics.DiskState {
	id := s.ActiveRootID()
	dir, err := s.Resolve(id)
	if err != nil {
		return diagnostics.DiskUnknown
	}
	return s.checkLogSpace(s.logVolume(id), dir, 0, true)
}

func (s *Store) AllowModelCapture() bool {
	return canLog(s.LogDiskState())
}

// CheckProfileSpace also covers ongoing CPU profile writes.
func (s *Store) CheckProfileSpace(size int) error {
	id := s.ActiveRootID()
	root, ok := s.Root(id)
	if !ok || size < 0 {
		return diagnostics.ErrLogSpace
	}
	if !canLog(s.checkLogSpace(s.logVolume(id), root.Directory, size, size == 0)) {
		return diagnostics.ErrLogSpace
	}
	return nil
}

func (s *Store) ProfileWriteError(err error) error {
	return s.logWriteError(s.logVolume(s.ActiveRootID()), err)
}
