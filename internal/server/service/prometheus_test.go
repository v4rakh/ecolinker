package service

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"git.myservermanager.com/varakh/ecolinker/internal/server/config"
	"git.myservermanager.com/varakh/ecolinker/internal/server/constant"
	mqtt "github.com/eclipse/paho.mqtt.golang"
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

type testMessage struct {
	mqtt.Message
	payload string
}

func (m testMessage) Topic() string   { return "topic" }
func (m testMessage) Qos() byte       { return 0 }
func (m testMessage) Retained() bool  { return false }
func (m testMessage) Payload() []byte { return []byte(m.payload) }

func newTestMessageHandler(s *PrometheusService) *EcoFlowMqttMessageHandler {
	return NewEcoFlowMqttMessageHandler("SN", constant.TopicKindQuota, false, s, NewMqttForwardService(nil, &config.MqttForward{}))
}

// TestConflictingMetricLabels pins that a value which changes its shape is skipped, since Prometheus panics
// when a metric is used with different labels.
func TestConflictingMetricLabels(t *testing.T) {
	tests := map[string][]string{
		"value then list": {`{"param":{"volt":1}}`, `{"param":{"volt":[1]}}`},
		"list then value": {`{"param":{"volt":[1]}}`, `{"param":{"volt":1}}`},
	}

	for name, payloads := range tests {
		t.Run(name, func(t *testing.T) {
			s, registry := newTestPrometheus(t, gin.New())
			h := newTestMessageHandler(s)

			for _, payload := range payloads {
				require.NotPanics(t, func() { h.processMessage(testMessage{payload: payload}) })
			}
			require.Len(t, metricLabels(t, registry, "ecolinker_volt"), 1, "the first shape must be kept")
		})
	}

	t.Run("collector and message", func(t *testing.T) {
		s, _ := newTestPrometheus(t, gin.New())
		require.NoError(t, s.RegisterGauge("ecolinker_volt", metricHelp, []string{"collector", metricLabelDevice}))
		require.NotPanics(t, func() { newTestMessageHandler(s).processMessage(testMessage{payload: `{"param":{"volt":1}}`}) })
	})
}

func TestIndexLabelsMatchTheirValues(t *testing.T) {
	s, registry := newTestPrometheus(t, gin.New())
	h := newTestMessageHandler(s)

	// repeated, since the order of a map is random
	for range 50 {
		h.processMessage(testMessage{payload: `{"param":{"mppt":[{"pv":[{"x":1},{"x":2},{"x":3}]}]}}`})
	}

	labels := metricLabels(t, registry, "ecolinker_mppt_pv_x")
	require.Len(t, labels, 3)
	for _, l := range labels {
		require.Equal(t, "0", l["index0"])
	}
}

func TestDisabledPrometheusIgnoresMetrics(t *testing.T) {
	s := NewPrometheusService(gin.New(), &config.Prometheus{})
	require.NotPanics(t, func() { newTestMessageHandler(s).processMessage(testMessage{payload: `{"param":{"volt":1}}`}) })
}
