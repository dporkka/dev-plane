package factoryspec

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"sort"
	"unicode/utf8"
)

type ResourceField struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Required bool   `json:"required"`
}
type ResourceModule struct {
	ID       string   `json:"id"`
	Requires []string `json:"requires"`
}
type ResourceDefinition struct {
	ID           string          `json:"id"`
	Module       string          `json:"module"`
	TenantScoped bool            `json:"tenant_scoped"`
	Fields       []ResourceField `json:"fields"`
}
type ResourceContractPlan struct {
	Version       int                    `json:"version"`
	Mode          string                 `json:"mode"`
	Modules       []ResourceModule       `json:"modules"`
	Resources     []ResourceDefinition   `json:"resources"`
	Relationships []ResourceRelationship `json:"relationships,omitempty"`
	Roles         []string               `json:"roles,omitempty"`
	DefaultAccess string                 `json:"default_access,omitempty"`
	Policies      []ResourcePolicy       `json:"policies,omitempty"`
}

var resourceID = regexp.MustCompile("^[a-z][a-z0-9_]{0,62}$")

// ValidateResourceContract accepts bounded declarative metadata only. Its
// output is advisory; it does not authorize source access or generate SQL.
func ValidateResourceContract(r io.Reader) (ResourceContractPlan, error) {
	var zero ResourceContractPlan
	invalid := errors.New("invalid resource contract")
	raw, err := io.ReadAll(io.LimitReader(r, MaxSpecBytes+1))
	if err != nil || len(raw) > MaxSpecBytes || !utf8.Valid(raw) {
		return zero, invalid
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if CheckJSON(dec, 0) != nil {
		return zero, invalid
	}
	if _, err = dec.Token(); err != io.EOF {
		return zero, invalid
	}
	root, err := specObject(raw, []string{"version", "modules", "resources"}, []string{"relationships", "roles", "default_access", "policies"})
	if err != nil {
		return zero, invalid
	}
	var version int
	if json.Unmarshal(root["version"], &version) != nil || (version != 1 && version != 2) || (version == 1 && len(root) != 3) {
		return zero, invalid
	}
	var modules, resources []json.RawMessage
	if json.Unmarshal(root["modules"], &modules) != nil || len(modules) == 0 || len(modules) > 64 || json.Unmarshal(root["resources"], &resources) != nil || len(resources) == 0 || len(resources) > 128 {
		return zero, invalid
	}
	byID := map[string]ResourceModule{}
	for _, item := range modules {
		if _, err = specObject(item, []string{"id", "requires"}, nil); err != nil {
			return zero, invalid
		}
		var m ResourceModule
		if json.Unmarshal(item, &m) != nil || !slug.MatchString(m.ID) || m.Requires == nil || len(m.Requires) > 64 {
			return zero, invalid
		}
		if _, exists := byID[m.ID]; exists {
			return zero, invalid
		}
		seen := map[string]bool{}
		for _, dep := range m.Requires {
			if !slug.MatchString(dep) || seen[dep] {
				return zero, invalid
			}
			seen[dep] = true
		}
		sort.Strings(m.Requires)
		byID[m.ID] = m
	}
	ids := make([]string, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	state := map[string]uint8{}
	ordered := make([]ResourceModule, 0, len(ids))
	var visit func(string) bool
	visit = func(id string) bool {
		if state[id] == 2 {
			return true
		}
		m, ok := byID[id]
		if !ok || state[id] == 1 {
			return false
		}
		state[id] = 1
		for _, dep := range m.Requires {
			if !visit(dep) {
				return false
			}
		}
		state[id] = 2
		ordered = append(ordered, m)
		return true
	}
	for _, id := range ids {
		if !visit(id) {
			return zero, errors.New("invalid resource module dependency graph")
		}
	}
	result := make([]ResourceDefinition, 0, len(resources))
	seen := map[string]bool{}
	reserved := map[string]bool{"id": true, "tenant_id": true, "created_at": true, "updated_at": true, "version": true, "deleted_at": true}
	kinds := map[string]bool{"string": true, "text": true, "integer": true, "decimal": true, "boolean": true, "date": true, "datetime": true, "email": true, "url": true, "uuid": true}
	for _, item := range resources {
		obj, e := specObject(item, []string{"id", "module", "tenant_scoped", "fields"}, nil)
		if e != nil {
			return zero, invalid
		}
		var def ResourceDefinition
		if json.Unmarshal(item, &def) != nil || !resourceID.MatchString(def.ID) || seen[def.ID] || !def.TenantScoped || len(def.Fields) == 0 || len(def.Fields) > 64 {
			return zero, invalid
		}
		if _, ok := byID[def.Module]; !ok {
			return zero, invalid
		}
		var fields []json.RawMessage
		if json.Unmarshal(obj["fields"], &fields) != nil {
			return zero, invalid
		}
		fieldSeen := map[string]bool{}
		for i, f := range def.Fields {
			if _, e = specObject(fields[i], []string{"id", "kind", "required"}, nil); e != nil {
				return zero, invalid
			}
			if !resourceID.MatchString(f.ID) || reserved[f.ID] || fieldSeen[f.ID] || !kinds[f.Kind] {
				return zero, invalid
			}
			fieldSeen[f.ID] = true
		}
		seen[def.ID] = true
		result = append(result, def)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	plan := ResourceContractPlan{Version: version, Mode: "plan-only", Modules: ordered, Resources: result}
	if version == 2 && !validateResourceV2(root, &plan) {
		return zero, invalid
	}
	return plan, nil
}
