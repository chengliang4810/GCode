package contracts

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// A virtual model has no provider/model separator, so its identity cannot collide
// with a configured provider's wire model ID. Renaming a route keeps its key.
const VirtualRouteProviderID = "virtual:"

type RouteStrategy string

const (
	RouteOrder  RouteStrategy = "order"
	RouteRotate RouteStrategy = "rotate"
	RouteWeight RouteStrategy = "weight"
	RouteManual RouteStrategy = "manual"
	RouteFit    RouteStrategy = "fit"
	RouteFast   RouteStrategy = "fast"
)

type VirtualRouteMember struct {
	ModelID string `json:"modelId"`
	Weight  int    `json:"weight,omitempty"`
}

type VirtualRoute struct {
	ID            string               `json:"id"`
	Name          string               `json:"name"`
	Strategy      RouteStrategy        `json:"strategy"`
	Members       []VirtualRouteMember `json:"members"`
	ManualModelID string               `json:"manualModelId,omitempty"`
}

func (r VirtualRoute) ModelKey() string { return VirtualRouteProviderID + r.ID }

func IsVirtualModel(key string) bool {
	return strings.HasPrefix(key, VirtualRouteProviderID) && !strings.Contains(key, "/")
}

func (r VirtualRoute) Validate() error {
	if strings.TrimSpace(r.ID) == "" || strings.ContainsAny(r.ID, "/:") || strings.TrimSpace(r.Name) == "" {
		return errors.New("virtual route ID and name are required")
	}
	switch r.Strategy {
	case RouteOrder, RouteRotate, RouteWeight, RouteManual, RouteFit, RouteFast:
	default:
		return errors.New("unknown virtual route strategy")
	}
	if len(r.Members) == 0 {
		return errors.New("add at least one route member")
	}
	seen := make(map[string]bool, len(r.Members))
	for _, m := range r.Members {
		if strings.TrimSpace(m.ModelID) == "" || IsVirtualModel(m.ModelID) || seen[m.ModelID] {
			return errors.New("route members must be distinct concrete models")
		}
		if m.Weight < 0 || m.Weight > 100 {
			return errors.New("route weights must be between 1 and 100")
		}
		seen[m.ModelID] = true
	}
	if r.Strategy == RouteManual && !seen[r.ManualModelID] {
		return errors.New("select the active route member")
	}
	return nil
}

func CloneVirtualRoutes(routes []VirtualRoute) []VirtualRoute {
	routes = slices.Clone(routes)
	for i := range routes {
		routes[i].Members = slices.Clone(routes[i].Members)
	}
	return routes
}

// UpdateVirtualRoute changes a single definition and leaves running tasks' copies intact.
func (s *Snapshot) UpdateVirtualRoute(c Command) error {
	id := c.ID
	if c.VirtualRoute != nil {
		id = c.VirtualRoute.ID
	}
	i := slices.IndexFunc(s.VirtualRoutes, func(r VirtualRoute) bool { return r.ID == id })
	routes := slices.Clone(s.VirtualRoutes)
	if c.Kind == "virtualRoute.delete" {
		if i < 0 {
			return fmt.Errorf("virtual route %q not found", id)
		}
		s.VirtualRoutes = slices.Delete(routes, i, i+1)
		return nil
	}
	if c.Kind != "virtualRoute.save" || c.VirtualRoute == nil {
		return errors.New("virtual route configuration is required")
	}
	r := *c.VirtualRoute
	r.Name = strings.TrimSpace(r.Name)
	if err := r.Validate(); err != nil {
		return err
	}
	for _, other := range routes {
		if other.ID != r.ID && strings.EqualFold(other.Name, r.Name) {
			return errors.New("virtual route name already exists")
		}
	}
	r.Members = slices.Clone(r.Members)
	if i < 0 {
		routes = append(routes, r)
	} else {
		routes[i] = r
	}
	s.VirtualRoutes = routes
	return nil
}

// ProjectVirtualRoutes makes host-owned definitions available to all model pickers.
func (s *Snapshot) ProjectVirtualRoutes() {
	s.Providers = slices.DeleteFunc(s.Providers, func(p Provider) bool { return p.ID == VirtualRouteProviderID })
	s.Models = slices.DeleteFunc(s.Models, func(m Model) bool { return IsVirtualModel(m.ID) })
	if len(s.VirtualRoutes) == 0 {
		return
	}
	group := Provider{ID: VirtualRouteProviderID, Name: "Virtual routes", Enabled: true, Status: "ready"}
	for _, r := range s.VirtualRoutes {
		group.Models = append(group.Models, r.ModelKey())
		s.Models = append(s.Models, Model{ID: r.ModelKey(), ProviderID: group.ID, Label: r.Name})
	}
	s.Providers = append(s.Providers, group)
}
