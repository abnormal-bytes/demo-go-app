package deps

import (
	"context"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

var (
	upDesc = prometheus.NewDesc(
		"dependency_up",
		"Whether a declared dependency passed its last readiness check (1) or not (0).",
		[]string{"dependency"}, nil,
	)
	checkDurationDesc = prometheus.NewDesc(
		"dependency_check_duration_seconds",
		"Duration of the last readiness check for a declared dependency.",
		[]string{"dependency"}, nil,
	)
)

// Registry implements prometheus.Collector so `prometheus.MustRegister(registry)`
// exposes dependency_up{dependency="..."} on /metrics.
var _ prometheus.Collector = (*Registry)(nil)

func (r *Registry) Describe(ch chan<- *prometheus.Desc) {
	ch <- upDesc
	ch <- checkDurationDesc
}

func (r *Registry) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), r.checkTimeout+time.Second)
	defer cancel()

	for _, result := range r.Check(ctx).Results {
		up := 0.0
		if result.OK {
			up = 1
		}
		ch <- prometheus.MustNewConstMetric(upDesc, prometheus.GaugeValue, up, result.Name)
		ch <- prometheus.MustNewConstMetric(checkDurationDesc, prometheus.GaugeValue, result.Latency.Seconds(), result.Name)
	}
}
