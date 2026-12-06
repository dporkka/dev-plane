package runtimes

import "fmt"

// NuOSSystemProfile composes existing offline worker and typed service inputs.
// Limits describe the entire worker, not a separate allowance per service.
type NuOSSystemProfile struct {
	Version       int                 `json:"version"`
	WorkerProfile string              `json:"worker_profile"`
	Target        string              `json:"target"`
	Limits        ResourceLimits      `json:"limits"`
	MaxServices   int                 `json:"max_services"`
	Services      NuOSServiceManifest `json:"services"`
}

// NuOSSystemPlan remains advisory. The existing trusted backend must enforce
// worker-wide limits and resolve the artifact-bound service catalog.
type NuOSSystemPlan struct {
	Worker              NuOSWorkerPlan
	Services            NuOSDinitPlan
	ExecutionAuthorized bool
}

func PlanNuOSSystem(profile NuOSSystemProfile, catalog map[string][]string, caps RuntimeCapabilities) (NuOSSystemPlan, error) {
	if profile.Version != 1 || profile.MaxServices < 1 || profile.MaxServices > 128 || len(profile.Services.Services) > profile.MaxServices {
		return NuOSSystemPlan{}, fmt.Errorf("invalid NuOS system profile version or service budget")
	}
	worker, err := PlanNuOSWorker(profile.WorkerProfile, profile.Target, profile.Limits, caps)
	if err != nil {
		return NuOSSystemPlan{}, err
	}
	services, err := RenderNuOSDinit(profile.Services, catalog)
	if err != nil {
		return NuOSSystemPlan{}, err
	}
	return NuOSSystemPlan{Worker: worker, Services: services}, nil
}
