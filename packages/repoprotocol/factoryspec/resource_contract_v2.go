package factoryspec

import (
	"encoding/json"
	"sort"
)

// ResourceRelationship is a declarative tenant-local reference to the target's
// UUID identity. It neither generates a foreign key nor authorizes a query.
type ResourceRelationship struct {
	SourceResource string `json:"source_resource"`
	SourceField    string `json:"source_field"`
	TargetResource string `json:"target_resource"`
	OnDelete       string `json:"on_delete"`
}

// ResourcePolicy describes a requested role grant, not an effective permission.
type ResourcePolicy struct {
	Resource string   `json:"resource"`
	Action   string   `json:"action"`
	Roles    []string `json:"roles"`
}

func validateResourceV2(root map[string]json.RawMessage, plan *ResourceContractPlan) bool {
	var relationships, policies []json.RawMessage
	var roles []string
	var defaultAccess string
	if json.Unmarshal(root["relationships"], &relationships) != nil || relationships == nil || len(relationships) > 512 ||
		json.Unmarshal(root["policies"], &policies) != nil || policies == nil || len(policies) > 512 ||
		json.Unmarshal(root["roles"], &roles) != nil || roles == nil || len(roles) > 64 ||
		json.Unmarshal(root["default_access"], &defaultAccess) != nil || defaultAccess != "deny" {
		return false
	}
	resources := make(map[string]map[string]string, len(plan.Resources))
	for _, resource := range plan.Resources {
		fields := map[string]string{}
		for _, field := range resource.Fields {
			fields[field.ID] = field.Kind
		}
		resources[resource.ID] = fields
	}
	roleSet := map[string]bool{}
	for _, role := range roles {
		if !slug.MatchString(role) || roleSet[role] {
			return false
		}
		roleSet[role] = true
	}
	sort.Strings(roles)
	links := make([]ResourceRelationship, 0, len(relationships))
	seenLinks := map[[2]string]bool{}
	for _, raw := range relationships {
		if _, err := specObject(raw, []string{"source_resource", "source_field", "target_resource", "on_delete"}, nil); err != nil {
			return false
		}
		var link ResourceRelationship
		if json.Unmarshal(raw, &link) != nil || link.OnDelete != "restrict" || resources[link.SourceResource][link.SourceField] != "uuid" {
			return false
		}
		if _, ok := resources[link.TargetResource]; !ok {
			return false
		}
		key := [2]string{link.SourceResource, link.SourceField}
		if seenLinks[key] {
			return false
		}
		seenLinks[key] = true
		links = append(links, link)
	}
	grants := make([]ResourcePolicy, 0, len(policies))
	seenGrants := map[[2]string]bool{}
	for _, raw := range policies {
		if _, err := specObject(raw, []string{"resource", "action", "roles"}, nil); err != nil {
			return false
		}
		var grant ResourcePolicy
		if json.Unmarshal(raw, &grant) != nil || len(grant.Roles) == 0 || len(grant.Roles) > 64 {
			return false
		}
		if _, ok := resources[grant.Resource]; !ok {
			return false
		}
		switch grant.Action {
		case "read", "create", "update", "delete":
		default:
			return false
		}
		key := [2]string{grant.Resource, grant.Action}
		if seenGrants[key] {
			return false
		}
		seenGrants[key] = true
		seenRoles := map[string]bool{}
		for _, role := range grant.Roles {
			if !roleSet[role] || seenRoles[role] {
				return false
			}
			seenRoles[role] = true
		}
		sort.Strings(grant.Roles)
		grants = append(grants, grant)
	}
	sort.Slice(links, func(i, j int) bool {
		if links[i].SourceResource != links[j].SourceResource {
			return links[i].SourceResource < links[j].SourceResource
		}
		return links[i].SourceField < links[j].SourceField
	})
	sort.Slice(grants, func(i, j int) bool {
		if grants[i].Resource != grants[j].Resource {
			return grants[i].Resource < grants[j].Resource
		}
		return grants[i].Action < grants[j].Action
	})
	plan.Relationships = links
	plan.Roles = roles
	plan.DefaultAccess = defaultAccess
	plan.Policies = grants
	return true
}
