package service

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"git.myservermanager.com/varakh/ecolinker/internal/server/config"
	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"
)

// newTestPrometheus returns a service with its own registry, since ginprom uses the global one.
func newTestPrometheus(t *testing.T, e *gin.Engine) (*PrometheusService, *prometheus.Registry) {
	t.Helper()

	registerer, gatherer := prometheus.DefaultRegisterer, prometheus.DefaultGatherer
	t.Cleanup(func() { prometheus.DefaultRegisterer, prometheus.DefaultGatherer = registerer, gatherer })
	registry := prometheus.NewRegistry()
	prometheus.DefaultRegisterer, prometheus.DefaultGatherer = registry, registry

	return NewPrometheusService(e, &config.Prometheus{Enabled: true, BasePath: "/", Path: "/metrics"}), registry
}

func metricLabels(t *testing.T, registry *prometheus.Registry, name string) []map[string]string {
	t.Helper()

	families, err := registry.Gather()
	require.NoError(t, err)

	var result []map[string]string
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		for _, metric := range family.GetMetric() {
			labels := make(map[string]string)
			for _, label := range metric.GetLabel() {
				labels[label.GetName()] = label.GetValue()
			}
			result = append(result, labels)
		}
	}
	return result
}

func TestHostHeaderDoesNotCreateMetrics(t *testing.T) {
	e := gin.New()
	s, registry := newTestPrometheus(t, e)
	e.Use(s.GetProm().Instrument())
	e.GET("/health", func(c *gin.Context) { c.Status(http.StatusOK) })

	for i := range 10 {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		req.Host = fmt.Sprintf("host%d", i)
		e.ServeHTTP(httptest.NewRecorder(), req)
	}

	require.Len(t, metricLabels(t, registry, "requests_total"), 1)
}
