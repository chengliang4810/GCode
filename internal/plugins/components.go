package plugins

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"gcode/internal/contracts"
)

func (b Bundle) componentID(kind, key string) string {
	digest := sha256.Sum256([]byte(key))
	return b.ID + "/" + kind + "/" + hex.EncodeToString(digest[:])
}

func (b Bundle) MarkdownComponentID(kind string, c MarkdownComponent) string {
	path := c.Path
	if relative, err := filepath.Rel(b.Root, path); err == nil {
		path = filepath.ToSlash(relative)
	}
	return b.componentID(kind, c.Name+"\x00"+path)
}

// ManagedComponents returns only the public metadata and saved preferences.
func (b Bundle) ManagedComponents() []contracts.PluginComponent {
	rows := []contracts.PluginComponent{}
	seen := map[string]bool{}
	b.selectComponents(func(row contracts.PluginComponent) bool {
		if !seen[row.ID] {
			rows = append(rows, row)
			seen[row.ID] = true
		}
		return false
	})
	return rows
}

// FilterComponents creates the runtime view of an installed bundle. Resource
// definitions in the input remain intact for later runs and child bundle reuse.
func (b Bundle) FilterComponents() Bundle {
	if b.Installation == nil {
		return b
	}
	return b.selectComponents(func(row contracts.PluginComponent) bool { return !row.Disabled })
}

func (b Bundle) selectComponents(keep func(contracts.PluginComponent) bool) Bundle {
	selected := b
	visit := func(id, kind, name, description string) bool {
		return keep(contracts.PluginComponent{
			ID: id, Kind: kind, Name: name, Description: description,
			Disabled: b.Installation != nil && b.Installation.DisabledComponents[id],
		})
	}
	for _, spec := range []struct {
		kind string
		src  []MarkdownComponent
		dst  *[]MarkdownComponent
	}{
		{kind: "skills", src: b.Skills, dst: &selected.Skills},
		{kind: "commands", src: b.Commands, dst: &selected.Commands},
		{kind: "agents", src: b.Agents, dst: &selected.Agents},
		{kind: "instructions", src: b.Instructions, dst: &selected.Instructions},
	} {
		*spec.dst = nil
		for _, c := range spec.src {
			owner := b.MarkdownComponentID(spec.kind, c)
			allowed := visit(owner, spec.kind, c.Name, c.Metadata.Description)
			// Attached hooks have their own preferences even when their owner is disabled.
			if spec.kind == "skills" || spec.kind == "commands" {
				c.Metadata.Hooks = b.selectHooks(owner, c.Name, c.Metadata.Hooks, visit)
			}
			if allowed {
				*spec.dst = append(*spec.dst, c)
			}
		}
	}
	selected.Hooks = b.selectHooks("", "", b.Hooks, visit)
	selected.MCPServers = make(map[string]MCPServer, len(b.MCPServers))
	for _, name := range slices.Sorted(maps.Keys(b.MCPServers)) {
		if visit(b.componentID("mcp", name), "mcp", name, "") {
			selected.MCPServers[name] = b.MCPServers[name]
		}
	}
	return selected
}

func (b Bundle) selectHooks(
	ownerID, ownerName string,
	hooks map[string][]HookMatcher,
	visit func(id, kind, name, description string) bool,
) map[string][]HookMatcher {
	filtered := make(map[string][]HookMatcher)
	occurrences := map[string]int{}
	for _, event := range slices.Sorted(maps.Keys(hooks)) {
		for group, match := range hooks[event] {
			selected := HookMatcher{Matcher: match.Matcher}
			for index, handler := range match.Hooks {
				// Hook declarations have no explicit identifier. Fingerprinting
				// their definition keeps different hooks distinct after reordering.
				definition, _ := json.Marshal(handler)
				key := ownerID + "\x00" + event + "\x00" + match.Matcher + "\x00" + string(definition)
				occurrences[key]++
				id := b.componentID("hooks", fmt.Sprintf("%s\x00%d", key, occurrences[key]))
				name := fmt.Sprintf("%s %d.%d", event, group+1, index+1)
				if ownerName != "" {
					name = ownerName + " · " + name
				}
				if visit(id, "hooks", name, "") {
					selected.Hooks = append(selected.Hooks, handler)
					selected.ComponentIDs = append(selected.ComponentIDs, id)
				}
			}
			if len(selected.Hooks) > 0 {
				filtered[event] = append(filtered[event], selected)
			}
		}
	}
	return filtered
}

// MCPServerDeclared includes servers filtered out by the runtime preferences,
// so their hooks retain the plugin namespace and cannot target a user server.
func (b Bundle) MCPServerDeclared(name string) bool {
	_, exists := b.MCPServers[name]
	return exists || b.Installation != nil && b.Installation.DisabledComponents[b.MCPComponentID(name)]
}

func (b Bundle) MCPComponentID(name string) string { return b.componentID("mcp", name) }

func (m *Manager) SetComponentEnabled(ctx context.Context, componentID string, enabled bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	owner, _, _ := strings.Cut(componentID, "/")
	m.opMu.Lock()
	defer m.opMu.Unlock()
	next := copyValue(m.data)
	for i := range next.Installations {
		install := &next.Installations[i]
		if install.ID != owner {
			continue
		}
		bundle, err := LoadInstallation(*install)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(bundle.ManagedComponents(), func(row contracts.PluginComponent) bool { return row.ID == componentID }) {
			break
		}
		if enabled {
			delete(install.DisabledComponents, componentID)
		} else {
			if install.DisabledComponents == nil {
				install.DisabledComponents = map[string]bool{}
			}
			install.DisabledComponents[componentID] = true
		}
		return m.commit(next)
	}
	return errors.New("installed plugin component not found")
}

// RuntimeComponentEnabled checks current preferences before reusing a component
// selected by a parent run or a persisted team assignment.
func (m *Manager) RuntimeComponentEnabled(componentID string) bool {
	owner, _, _ := strings.Cut(componentID, "/")
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, install := range m.data.Installations {
		if install.ID == owner {
			return install.Enabled && !install.DisabledComponents[componentID]
		}
	}
	return false
}

// RefreshRuntimeBundles keeps the parent's immutable definitions and applies
// the current preferences before starting a child execution.
func (m *Manager) RefreshRuntimeBundles(bundles []Bundle) []Bundle {
	m.mu.RLock()
	defer m.mu.RUnlock()
	selected := selectInstallations(m.data.Installations)
	result := make([]Bundle, 0, len(bundles))
	for _, bundle := range bundles {
		if bundle.Installation == nil {
			result = append(result, bundle)
			continue
		}
		current, exists := selected[bundle.ID]
		if !exists || !current.Enabled || !current.InstalledAt.Equal(bundle.Installation.InstalledAt) {
			continue
		}
		if len(installationIssues(current, selected, map[string]bool{})) != 0 {
			continue
		}
		install := *bundle.Installation
		install.Enabled = current.Enabled
		install.DisabledComponents = maps.Clone(current.DisabledComponents)
		bundle.Installation = &install
		result = append(result, bundle)
	}
	return result
}
