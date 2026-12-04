package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"git.myservermanager.com/varakh/ecolinker/internal/float"
	"git.myservermanager.com/varakh/ecolinker/internal/meta"
	"git.myservermanager.com/varakh/ecolinker/internal/server/constant"
	"git.myservermanager.com/varakh/go-ecoflow"
	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/rs/zerolog/log"
)

const (
	metricHelp = "Consult documentation of your device"
)

type EcoFlowMqttMessageHandler struct {
	DeviceSN           string
	TopicKind          constant.TopicKind
	DebugMessages      bool
	prometheusService  *PrometheusService
	mqttForwardService *MqttForwardService
}

func NewEcoFlowMqttMessageHandler(deviceSN string, topicKind constant.TopicKind, debugMessages bool, p *PrometheusService, m *MqttForwardService) *EcoFlowMqttMessageHandler {
	return &EcoFlowMqttMessageHandler{
		DeviceSN:           deviceSN,
		TopicKind:          topicKind,
		DebugMessages:      debugMessages,
		prometheusService:  p,
		mqttForwardService: m,
	}
}

// HandleMessage handles quota EcoFlow mqtt messages
func (h *EcoFlowMqttMessageHandler) HandleMessage(_ mqtt.Client, message mqtt.Message) {
	go func() {
		// a panic in a goroutine would stop the whole application
		defer func() {
			if r := recover(); r != nil {
				log.Error().Msgf("Processing message from topic '%s' panicked: %v", message.Topic(), r)
			}
		}()
		h.processMessage(message)
	}()
}

// processMessage processes the message (should be called in another goroutine if heavy lifting is done)
func (h *EcoFlowMqttMessageHandler) processMessage(message mqtt.Message) {
	received := float64(time.Now().Unix())

	generalMetricLabels := []string{metricLabelDevice, "topicKind"}
	genericMetricLabelValues := []string{h.DeviceSN, h.TopicKind.String()}

	if promErr := h.prometheusService.RegisterCounter(constant.MetricEcoFlowMqttMessagesReceived, constant.MetricEcoFlowMqttMessagesReceivedHelp, generalMetricLabels); promErr != nil {
		if !errors.Is(promErr, ErrPrometheusMetricAlreadyRegistered) {
			log.Warn().Err(promErr).Msgf("Unable to register prometheus metric for '%s'", constant.MetricEcoFlowMqttMessagesReceived)
		}
	}

	if promErr := h.prometheusService.IncreaseCounter(constant.MetricEcoFlowMqttMessagesReceived, genericMetricLabelValues); promErr != nil {
		log.Warn().Err(promErr).Msgf("Unable to set prometheus metric for '%s'", constant.MetricEcoFlowMqttMessagesReceived)
	}

	if promErr := h.prometheusService.RegisterGauge(constant.MetricEcoFlowMqttMessageLastReceived, constant.MetricEcoFlowMqttMessageLastReceivedHelp, generalMetricLabels); promErr != nil {
		if !errors.Is(promErr, ErrPrometheusMetricAlreadyRegistered) {
			log.Warn().Err(promErr).Msgf("Unable to register prometheus metric for '%s'", constant.MetricEcoFlowMqttMessageLastReceived)
		}
	}
	if promErr := h.prometheusService.SetGauge(constant.MetricEcoFlowMqttMessageLastReceived, genericMetricLabelValues, received); promErr != nil {
		log.Warn().Err(promErr).Msgf("Unable to set prometheus metric for '%s'", constant.MetricEcoFlowMqttMessageLastReceived)
	}

	var err error
	var data ecoflow.MqttOpenMessage

	if err = json.Unmarshal(message.Payload(), &data); err != nil {
		log.Error().Err(err).Msgf("Unable to parse message from topic '%s'", message.Topic())
		return
	}

	if h.DebugMessages {
		log.Debug().Msgf("Message from topic '%s': %+v", message.Topic(), data)
		var b []byte
		if b, err = json.MarshalIndent(data, "", "  "); err != nil {
			log.Warn().Err(err).Msg("Unable to marshal message")
		} else {
			log.Debug().Msgf("Parsed message payload: %s", string(b))
		}
	}

	forwardTopic := fmt.Sprintf("/%s/%s/%s", strings.ToLower(meta.Name), h.DeviceSN, strings.ToLower(h.TopicKind.String()))
	if err = h.mqttForwardService.Publish(forwardTopic, message.Qos(), message.Retained(), message.Payload()); err != nil {
		log.Warn().Err(err).Msg("Unable to forward message")
	}

	if data.Param == nil || data.Param != nil && len(data.Param) == 0 {
		return
	}

	if promErr := h.prometheusService.RegisterGauge(constant.MetricEcoFlowMqttMessageLastReceivedWithPayload, constant.MetricEcoFlowMqttMessageLastReceivedWithPayloadHelp, generalMetricLabels); promErr != nil {
		if !errors.Is(promErr, ErrPrometheusMetricAlreadyRegistered) {
			log.Warn().Err(promErr).Msgf("Unable to register prometheus metric for '%s'", constant.MetricEcoFlowMqttMessageLastReceived)
		}
	}
	if promErr := h.prometheusService.SetGauge(constant.MetricEcoFlowMqttMessageLastReceivedWithPayload, genericMetricLabelValues, received); promErr != nil {
		log.Warn().Err(promErr).Msgf("Unable to set prometheus metric for '%s'", constant.MetricEcoFlowMqttMessageLastReceivedWithPayloadHelp)
	}

	flattenedPayload := make(map[string]interface{})
	flatten(data.Param, flattenedPayload)

	if h.DebugMessages {
		var b []byte
		if b, err = json.MarshalIndent(flattenedPayload, "", "  "); err != nil {
			log.Warn().Err(err).Msg("Unable to marshal message")
		} else {
			log.Debug().Msgf("Flattened message param payload: %s", string(b))
		}
	}

	extracted := extractIndicesAndValueList(flattenedPayload)

	for _, valueMap := range extracted {
		metricValue, ok := float.ToFloat(valueMap.Value)

		if !ok {
			log.Debug().Msgf("Unable to cast value to prometheus metric value: %v [tried to cast %+v]", metricValue, valueMap.Value)
			continue
		}

		metricKey := fmt.Sprintf("%s_%s", strings.ToLower(meta.Name), valueMap.Key)

		indexNames, indexValues := valueMap.labels()

		metricLabelKeys := make([]string, 0, 1+len(indexNames))
		metricLabelKeys = append(metricLabelKeys, metricLabelDevice)
		metricLabelKeys = append(metricLabelKeys, indexNames...)

		metricLabelValues := append([]string{h.DeviceSN}, indexValues...)

		if promErr := h.prometheusService.RegisterGauge(metricKey, metricHelp, metricLabelKeys); promErr != nil {
			if !errors.Is(promErr, ErrPrometheusMetricAlreadyRegistered) {
				log.Warn().Err(promErr).Msgf("Unable to register prometheus metric for '%s'", valueMap.Key)
				continue
			}
		}
		if promErr := h.prometheusService.SetGauge(metricKey, metricLabelValues, metricValue); promErr != nil {
			log.Warn().Err(promErr).Msgf("Unable to set prometheus metric for '%s'", valueMap.Key)
			continue
		}
	}
}
