package contracts

import "context"

// HostStatus is the minimal liveness fact a monitoring probe needs. It carries
// counters only: no conversation content, credentials or provider data.
type HostStatus struct {
	Revision uint64 `json:"revision"`
	Sequence uint64 `json:"sequence"`
}

// HostStatusService reports the host's own counters without building a snapshot.
// A busy host must still answer it, so implementations may not take the paths
// that a full snapshot needs.
type HostStatusService interface {
	HostStatus(context.Context) (HostStatus, error)
}
