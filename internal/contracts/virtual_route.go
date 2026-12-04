package contracts

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// VirtualRouteProviderID namespaces route selections so that a route cannot be
// sent to a provider as if it were a concrete model ID. A route's ID is its
// durable identity; changing Name or Alias must not change ModelKey.
const VirtualRouteProviderID = "virtual:"

const (
	VirtualRouteFable  = "fable"
	VirtualRouteOpus   = "opus"
	VirtualRouteSonnet = "sonnet"
	VirtualRouteHaiku  = "haiku"
	BuiltinRouteFable  = VirtualRouteFable
	BuiltinRouteOpus   = VirtualRouteOpus
	BuiltinRouteSonnet = VirtualRouteSonnet
	BuiltinRouteHaiku  = VirtualRouteHaiku
)

// BuiltinVirtualRouteNames is deliberately ordered for the settings page and
// for deterministic model-picker snapshots.
var builtinVirtualRouteNames = []string{
	VirtualRouteFable,
	VirtualRouteOpus,
	VirtualRouteSonnet,
	VirtualRouteHaiku,
}

type VirtualRouteMember struct {
	ModelID string `json:"modelId"`
}

type VirtualRoute struct {
	ID      string               `json:"id"`
	Name    string               `json:"name"`
	Alias   string               `json:"alias,omitempty"`
	Builtin bool                 `json:"builtin,omitempty"`
	Members []VirtualRouteMember `json:"members"`
}

func (r VirtualRoute) ModelKey() string { return VirtualRouteProviderID + r.ID }

func IsVirtualModel(key string) bool {
	key = strings.TrimSpace(key)
	return strings.HasPrefix(key, VirtualRouteProviderID) && !strings.Contains(key, "/")
}

// BuiltinVirtualRouteNames returns a defensive copy of the stable built-in
// route IDs.
func BuiltinVirtualRouteNames() []string {
	return slices.Clone(builtinVirtualRouteNames)
}

// BuiltinVirtualRoutes returns empty, ordered definitions for the four stable
// routes. Saved state overlays aliases and members through UpdateVirtualRoute.
func BuiltinVirtualRoutes() []VirtualRoute {
	routes := make([]VirtualRoute, 0, len(builtinVirtualRouteNames))
	for _, id := range builtinVirtualRouteNames {
		routes = append(routes, builtinVirtualRoute(id))
	}
	return routes
}

func IsBuiltinVirtualRouteID(id string) bool {
	id = normalizeRouteName(id)
	return slices.Contains(builtinVirtualRouteNames, id)
}

func builtinVirtualRoute(id string) VirtualRoute {
	return VirtualRoute{ID: id, Name: id, Builtin: true, Members: []VirtualRouteMember{}}
}

func normalizeRouteName(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func sameRouteName(left, right string) bool {
	return normalizeRouteName(left) != "" && normalizeRouteName(left) == normalizeRouteName(right)
}

// Validate checks one route in isolation. Name/alias uniqueness is a property
// of the route set and is checked by ValidateVirtualRoutes or UpdateVirtualRoute.
// Empty members are legal here: a child agent may select an empty route and
// then fall back to its parent, while the main conversation rejects it at the
// execution boundary.
func (r VirtualRoute) Validate() error {
	r.ID = strings.TrimSpace(r.ID)
	r.Name = strings.TrimSpace(r.Name)
	r.Alias = strings.TrimSpace(r.Alias)
	if r.ID == "" || strings.ContainsAny(r.ID, "/:") {
		return errors.New("virtual route ID is required and cannot contain '/' or ':'")
	}
	if normalized, err := NormalizeSubagentModelName(r.Name); err != nil {
		return fmt.Errorf("virtual route name: %w", err)
	} else if normalized != r.Name {
		return errors.New("virtual route name must be trimmed")
	}
	if r.Alias != "" {
		if normalized, err := NormalizeSubagentModelName(r.Alias); err != nil {
			return fmt.Errorf("virtual route alias: %w", err)
		} else if normalized != r.Alias {
			return errors.New("virtual route alias must be trimmed")
		}
	}
	if normalizeRouteName(r.Alias) == "inherit" {
		return errors.New("virtual route alias is reserved")
	}
	if IsBuiltinVirtualRouteID(r.ID) {
		if !sameRouteName(r.Name, r.ID) {
			return fmt.Errorf("built-in virtual route %q has a fixed name", r.ID)
		}
		if r.Alias != "" && normalizeRouteName(r.Alias) == normalizeRouteName(r.ID) {
			return errors.New("virtual route alias must differ from its name")
		}
	} else {
		if r.Builtin {
			return errors.New("only the four built-in virtual routes may be marked builtin")
		}
		if r.Name == "" || normalizeRouteName(r.Name) == "inherit" || IsBuiltinVirtualRouteID(r.Name) {
			return errors.New("custom virtual route name is reserved or empty")
		}
		if r.Alias != "" {
			return errors.New("custom virtual routes cannot define an alias")
		}
	}
	seen := make(map[string]bool, len(r.Members))
	for _, member := range r.Members {
		id := strings.TrimSpace(member.ModelID)
		if id == "" || IsVirtualModel(id) || seen[id] {
			return errors.New("route members must be distinct concrete models")
		}
		seen[id] = true
	}
	return nil
}

func normalizeVirtualRoute(r VirtualRoute) VirtualRoute {
	r.ID = strings.TrimSpace(r.ID)
	r.Alias = strings.TrimSpace(r.Alias)
	if IsBuiltinVirtualRouteID(r.ID) {
		r.ID = normalizeRouteName(r.ID)
		r.Name = r.ID
		r.Builtin = true
	} else {
		r.Name = strings.TrimSpace(r.Name)
		r.Builtin = false
	}
	r.Members = slices.Clone(r.Members)
	for i := range r.Members {
		r.Members[i].ModelID = strings.TrimSpace(r.Members[i].ModelID)
	}
	return r
}

func materializeVirtualRoutes(routes []VirtualRoute) []VirtualRoute {
	byID := make(map[string]VirtualRoute, len(routes))
	for _, route := range routes {
		route = normalizeVirtualRoute(route)
		if route.ID != "" {
			byID[normalizeRouteName(route.ID)] = route
		}
	}
	result := make([]VirtualRoute, 0, len(builtinVirtualRouteNames)+len(routes))
	for _, id := range builtinVirtualRouteNames {
		route := builtinVirtualRoute(id)
		if saved, ok := byID[id]; ok {
			route = saved
			route.ID, route.Name, route.Builtin = id, id, true
		}
		result = append(result, route)
		delete(byID, id)
	}
	for _, route := range routes {
		id := normalizeRouteName(route.ID)
		if id == "" || IsBuiltinVirtualRouteID(id) {
			continue
		}
		if saved, ok := byID[id]; ok {
			result = append(result, saved)
			delete(byID, id)
		}
	}
	return result
}

// FindVirtualRoute resolves a private stable ID only when name has the
// VirtualRouteProviderID prefix. Bare values are public names and, when
// allowAlias is true, built-in aliases; a renamed route's old private ID must
// never shadow a newly-created public name. The returned route owns its member
// slice and may be edited by the caller.
func FindVirtualRoute(routes []VirtualRoute, name string, allowAlias bool) (VirtualRoute, bool) {
	query := strings.TrimSpace(name)
	privateID := strings.HasPrefix(query, VirtualRouteProviderID)
	if privateID {
		query = strings.TrimPrefix(query, VirtualRouteProviderID)
	}
	if normalizeRouteName(query) == "" || normalizeRouteName(query) == "inherit" {
		return VirtualRoute{}, false
	}
	for _, route := range materializeVirtualRoutes(routes) {
		matches := sameRouteName(route.ID, query)
		if !privateID {
			matches = sameRouteName(route.Name, query) || (allowAlias && sameRouteName(route.Alias, query))
		}
		if matches {
			route.Members = slices.Clone(route.Members)
			return route, true
		}
	}
	return VirtualRoute{}, false
}

// ValidateVirtualRoutes validates the durable route set, including the four
// stable built-ins and global uniqueness of names and aliases.
func ValidateVirtualRoutes(routes []VirtualRoute) error {
	rawIDs := make(map[string]bool, len(routes))
	for _, route := range routes {
		id := normalizeRouteName(route.ID)
		if id == "" {
			continue
		}
		if rawIDs[id] {
			return fmt.Errorf("virtual route ID %q already exists", route.ID)
		}
		rawIDs[id] = true
		if IsBuiltinVirtualRouteID(id) && !sameRouteName(route.Name, id) {
			return fmt.Errorf("built-in virtual route %q has an immutable identity", route.ID)
		}
	}
	all := materializeVirtualRoutes(routes)
	identifiers := make(map[string]bool, len(all)*2)
	ids := make(map[string]bool, len(all))
	for _, route := range all {
		route = normalizeVirtualRoute(route)
		if err := route.Validate(); err != nil {
			return err
		}
		id := normalizeRouteName(route.ID)
		if ids[id] {
			return fmt.Errorf("virtual route ID %q already exists", route.ID)
		}
		ids[id] = true
		for _, value := range []string{route.Name, route.Alias} {
			key := normalizeRouteName(value)
			if key == "" {
				continue
			}
			if identifiers[key] {
				return errors.New("A virtual route already uses this name or alias.")
			}
			identifiers[key] = true
		}
	}
	for _, route := range all {
		for _, member := range route.Members {
			if IsVirtualModel(member.ModelID) {
				return fmt.Errorf("virtual route %q cannot contain another virtual route", route.Name)
			}
			if _, ok := FindVirtualRoute(all, member.ModelID, true); ok {
				return fmt.Errorf("virtual route %q cannot contain route member %q", route.Name, member.ModelID)
			}
		}
	}
	return nil
}

// CloneVirtualRoutes freezes route definitions at task admission.
func CloneVirtualRoutes(routes []VirtualRoute) []VirtualRoute {
	routes = slices.Clone(routes)
	for i := range routes {
		routes[i].Members = slices.Clone(routes[i].Members)
	}
	return routes
}

// UpdateVirtualRoute changes a single definition and leaves running tasks'
// copies intact. Built-ins can be edited for members or Alias, but their IDs
// and names are immutable and they cannot be deleted.
func (s *Snapshot) UpdateVirtualRoute(c Command) error {
	routes := materializeVirtualRoutes(s.VirtualRoutes)
	if c.Kind == "virtualRoute.delete" {
		id := strings.TrimSpace(c.ID)
		if id == "" {
			return errors.New("virtual route ID is required")
		}
		if IsBuiltinVirtualRouteID(id) {
			return errors.New("built-in virtual routes cannot be deleted")
		}
		i := slices.IndexFunc(routes, func(route VirtualRoute) bool { return route.ID == id })
		if i < 0 {
			return fmt.Errorf("virtual route %q not found", id)
		}
		routes = slices.Delete(routes, i, i+1)
		if err := ValidateVirtualRoutes(routes); err != nil {
			return err
		}
		s.VirtualRoutes = routes
		return nil
	}
	if c.Kind != "virtualRoute.save" || c.VirtualRoute == nil {
		return errors.New("virtual route configuration is required")
	}
	route := normalizeVirtualRoute(*c.VirtualRoute)
	if err := route.Validate(); err != nil {
		return err
	}
	index := slices.IndexFunc(routes, func(candidate VirtualRoute) bool { return candidate.ID == route.ID })
	if index < 0 {
		routes = append(routes, route)
	} else {
		// The ID is the durable identity. Editing a custom route changes its
		// display fields and members in place, never its position or identity.
		routes[index] = route
	}
	if err := ValidateVirtualRoutes(routes); err != nil {
		return err
	}
	s.VirtualRoutes = routes
	return nil
}

// ProjectVirtualRoutes keeps all definitions (including empty built-ins) in the
// settings snapshot while exposing only runnable routes to model pickers.
func (s *Snapshot) ProjectVirtualRoutes() {
	s.VirtualRoutes = materializeVirtualRoutes(s.VirtualRoutes)
	s.Providers = slices.DeleteFunc(s.Providers, func(provider Provider) bool { return provider.ID == VirtualRouteProviderID })
	s.Models = slices.DeleteFunc(s.Models, func(model Model) bool { return IsVirtualModel(model.ID) })
	group := Provider{ID: VirtualRouteProviderID, Name: "Virtual routes", Enabled: true, Status: "ready"}
	for _, route := range s.VirtualRoutes {
		if len(route.Members) == 0 {
			continue
		}
		group.Models = append(group.Models, route.ModelKey())
		s.Models = append(s.Models, Model{ID: route.ModelKey(), ProviderID: group.ID, Label: route.Name})
	}
	if len(group.Models) > 0 {
		s.Providers = append(s.Providers, group)
	}
}

var reasoningLevelOrder = []string{"minimal", "low", "medium", "high", "xhigh", "max"}

func normalizeReasoningLevel(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "extra high" {
		return "xhigh"
	}
	return value
}

// MatchReasoningLevel chooses a route-wide effort. A positive request matches
// exactly, then the nearest supported level above it, then below it. none is a
// separate opt-in and never participates in up/down matching. An empty request
// selects the minimum positive level; it never turns into none.
func MatchReasoningLevel(levels []string, requested string) (string, bool) {
	available := make(map[string]bool, len(levels))
	for _, level := range levels {
		level = normalizeReasoningLevel(level)
		if level == "none" || slices.Contains(reasoningLevelOrder, level) {
			available[level] = true
		}
	}
	requested = normalizeReasoningLevel(requested)
	if requested == "none" {
		if available["none"] {
			return "none", true
		}
		return "", false
	}
	if requested == "" {
		for _, level := range reasoningLevelOrder {
			if available[level] {
				return level, true
			}
		}
		return "", false
	}
	index := slices.Index(reasoningLevelOrder, requested)
	if index < 0 {
		return "", false
	}
	for _, level := range reasoningLevelOrder[index:] {
		if available[level] {
			return level, true
		}
	}
	for i := index - 1; i >= 0; i-- {
		if available[reasoningLevelOrder[i]] {
			return reasoningLevelOrder[i], true
		}
	}
	return "", false
}
