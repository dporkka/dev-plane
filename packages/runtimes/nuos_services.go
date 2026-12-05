package runtimes

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
)

// NuOSServiceManifest is a local, versioned supervisor description, not an
// admission grant. Programs resolve through an independently trusted catalog.
// Version 1 supports supervisor process-started readiness only, no restart.
type NuOSServiceManifest struct {
	Version  int           `json:"version"`
	Services []NuOSService `json:"services"`
}
type NuOSService struct {
	Name        string   `json:"name"`
	Program     string   `json:"program"`
	Required    []string `json:"required"`
	Optional    []string `json:"optional"`
	StopSeconds int      `json:"stop_seconds"`
}
type NuOSDinitPlan struct {
	Order               []string
	Files               map[string]string
	ExecutionAuthorized bool
}

var nuosServiceName = regexp.MustCompile("^[a-z][a-z0-9-]{0,62}$")
var nuosServiceToken = regexp.MustCompile("^[a-zA-Z0-9_./:+-]{1,256}$")

// RenderNuOSDinit renders only data. The caller must supply an approved,
// immutable, artifact-bound program catalog; this routine does not establish
// that trust, install files, start Dinit, grant credentials or run commands.
// Restricted tokens deliberately avoid shell/config expansion and quoting.
func RenderNuOSDinit(m NuOSServiceManifest, catalog map[string][]string) (NuOSDinitPlan, error) {
	if m.Version != 1 || len(m.Services) == 0 || len(m.Services) > 128 {
		return NuOSDinitPlan{}, fmt.Errorf("invalid service manifest version or count")
	}
	services := make(map[string]NuOSService, len(m.Services))
	for _, s := range m.Services {
		if !nuosServiceName.MatchString(s.Name) || s.Name == "boot" || !nuosServiceName.MatchString(s.Program) || s.StopSeconds < 1 || s.StopSeconds > 120 || len(s.Required)+len(s.Optional) > 128 {
			return NuOSDinitPlan{}, fmt.Errorf("invalid service identity or limits")
		}
		if _, ok := services[s.Name]; ok {
			return NuOSDinitPlan{}, fmt.Errorf("duplicate service %s", s.Name)
		}
		args := catalog[s.Program]
		if len(args) == 0 || len(args) > 32 || !path.IsAbs(args[0]) || path.Clean(args[0]) != args[0] || args[0] == "/" {
			return NuOSDinitPlan{}, fmt.Errorf("invalid catalog program for %s", s.Name)
		}
		for _, arg := range args {
			if !nuosServiceToken.MatchString(arg) {
				return NuOSDinitPlan{}, fmt.Errorf("unsafe catalog token for %s", s.Name)
			}
		}
		services[s.Name] = s
	}
	indegree := map[string]int{}
	dependents := map[string][]string{}
	for name, s := range services {
		seen := map[string]bool{}
		for _, group := range [][]string{s.Required, s.Optional} {
			for _, dep := range group {
				if _, ok := services[dep]; !ok || dep == name || seen[dep] {
					return NuOSDinitPlan{}, fmt.Errorf("invalid dependency %s for %s", dep, name)
				}
				seen[dep] = true
				dependents[dep] = append(dependents[dep], name)
			}
		}
		indegree[name] = len(seen)
	}
	// Fresh Dinit 0.23 loading permits recursion levels 0 through 31.
	// Both required and optional edges participate in the load graph.
	depth := make(map[string]int, len(services))
	order := make([]string, 0, len(services))
	for len(indegree) > 0 {
		ready := []string{}
		for n, k := range indegree {
			if k == 0 {
				ready = append(ready, n)
			}
		}
		if len(ready) == 0 {
			return NuOSDinitPlan{}, fmt.Errorf("service dependency cycle")
		}
		sort.Strings(ready)
		n := ready[0]
		order = append(order, n)
		delete(indegree, n)
		for _, d := range dependents[n] {
			if next := depth[n] + 1; next > depth[d] {
				if next >= 32 {
					return NuOSDinitPlan{}, fmt.Errorf("service dependency depth exceeds fresh Dinit load limit")
				}
				depth[d] = next
			}
			indegree[d]--
		}
	}
	files := make(map[string]string, len(services))
	for _, name := range order {
		s := services[name]
		var b strings.Builder
		fmt.Fprintf(&b, "type = process\ncommand = %s\nrestart = false\nstop-timeout = %d\n", strings.Join(catalog[s.Program], " "), s.StopSeconds)
		for i, group := range [][]string{s.Required, s.Optional} {
			deps := append([]string(nil), group...)
			sort.Strings(deps)
			directive := "depends-on"
			if i == 1 {
				directive = "waits-for"
			}
			for _, dep := range deps {
				fmt.Fprintf(&b, "%s = %s\n", directive, dep)
			}
		}
		files[name] = b.String()
	}
	return NuOSDinitPlan{Order: order, Files: files}, nil
}
