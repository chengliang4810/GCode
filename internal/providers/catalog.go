package providers

import (
	"context"
	"sync"
	"sync/atomic"

	"gcode/internal/contracts"
	"gcode/internal/modelcatalog"
)

type Catalog struct {
	*modelcatalog.Cache
	pending atomic.Bool
	jobs    sync.WaitGroup
	changed func()
}

func NewCatalog(cache *modelcatalog.Cache, changed func()) *Catalog {
	return &Catalog{Cache: cache, changed: changed}
}

func (c *Catalog) State(hasModels bool) contracts.ModelCatalogState {
	status := c.Status()
	switch {
	case c.pending.Load() || status.Refreshing || !status.Synced && c.NeedsRefresh():
		return contracts.ModelCatalogState{State: contracts.CatalogLoading}
	case !status.Synced && status.Err != nil:
		return contracts.ModelCatalogState{State: contracts.CatalogError, Error: status.Err.Error()}
	case !hasModels:
		return contracts.ModelCatalogState{State: contracts.CatalogEmpty}
	default:
		return contracts.ModelCatalogState{State: contracts.CatalogReady}
	}
}

func (c *Catalog) Start(ctx context.Context) {
	c.jobs.Go(func() { c.Run(ctx) })
	c.jobs.Go(func() {
		for {
			changes := c.Changes()
			c.changed()
			select {
			case <-changes:
			case <-ctx.Done():
				return
			}
		}
	})
}

func (c *Catalog) Request(ctx context.Context) {
	if !c.pending.CompareAndSwap(false, true) {
		return
	}
	c.jobs.Go(func() {
		_ = c.Refresh(ctx)
		c.pending.Store(false)
		c.changed()
	})
}

func (c *Catalog) Wait() { c.jobs.Wait() }
