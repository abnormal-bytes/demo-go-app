package observability

import (
	"runtime"

	"github.com/prometheus/client_golang/prometheus"
)

// RegisterBuildInfo exposes app_build_info{version,commit,go_version} 1, so
// dashboards can show which version is running and alerts can spot rollouts.
func RegisterBuildInfo(reg prometheus.Registerer, version, commit string) {
	info := prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "app_build_info",
		Help: "Build information; the value is always 1.",
		ConstLabels: prometheus.Labels{
			"version":    version,
			"commit":     commit,
			"go_version": runtime.Version(),
		},
	})
	info.Set(1)
	reg.MustRegister(info)
}

// RegisterReadiness exposes app_ready (1 or 0), mirroring process readiness
// (listening and not shutting down). Dependency health is dependency_up.
func RegisterReadiness(reg prometheus.Registerer, ready func() bool) {
	reg.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "app_ready",
		Help: "1 when the process is listening and not shutting down.",
	}, func() float64 {
		if ready() {
			return 1
		}
		return 0
	}))
}
