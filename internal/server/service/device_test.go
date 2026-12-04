package service

import (
	"testing"

	"git.myservermanager.com/varakh/ecolinker/internal/server/config"
	"git.myservermanager.com/varakh/ecolinker/internal/server/constant"
	"git.myservermanager.com/varakh/ecolinker/internal/server/model"
	"git.myservermanager.com/varakh/ecolinker/internal/server/repository"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type testDeviceRepo struct{ repository.DeviceRepository }

func (testDeviceRepo) FindBySN(sn string) (*model.Device, error) { return &model.Device{SN: sn}, nil }
func (testDeviceRepo) Delete(string) (int64, error)              { return 1, nil }

type testSubscriptionRepo struct {
	repository.MqttSubscriptionRepository
}

func (testSubscriptionRepo) FindAll(sn string) ([]*model.MqttSubscription, error) {
	return []*model.MqttSubscription{{DeviceSN: sn, TopicKind: constant.TopicKindQuota.String()}}, nil
}
func (testSubscriptionRepo) FindById(string) (*model.MqttSubscription, error) {
	return &model.MqttSubscription{DeviceSN: "SN", TopicKind: constant.TopicKindQuota.String()}, nil
}
func (testSubscriptionRepo) Delete(string) (int64, error) { return 1, nil }

type testCollectorRepo struct {
	repository.CollectorRepository
	collector *model.Collector
}

func (r testCollectorRepo) FindAll(string) ([]*model.Collector, error) {
	return []*model.Collector{r.collector}, nil
}

func jobNames(s *TaskService) []string {
	var names []string
	for _, job := range s.scheduler.Jobs() {
		names = append(names, job.Name())
	}
	return names
}

func newTestTaskService(t *testing.T) *TaskService {
	t.Helper()

	// not started, so that jobs stay in the list
	s, err := NewTaskService(&config.App{TimeZone: "Etc/UTC"}, &config.Lock{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.scheduler.Shutdown() })
	return s
}

func TestDeleteDeviceStopsItsTasks(t *testing.T) {
	tasks := newTestTaskService(t)
	collector := &model.Collector{ID: uuid.New(), DeviceSN: "SN", Frequency: "1h"}
	collectors := NewCollectorService(nil, nil, tasks, nil, testCollectorRepo{collector: collector})
	require.NoError(t, collectors.Init())
	require.Len(t, jobNames(tasks), 1)

	s := NewDeviceService(NewMqttSubscriptionReadService(testSubscriptionRepo{}), NewEcoFlowMqttTask(nil, nil, nil, tasks, nil), collectors, testDeviceRepo{})
	require.NoError(t, s.Delete("SN"))

	require.Equal(t, []string{jobNameEcoFlowMqttUnsubscribe}, jobNames(tasks))
}

func TestDeleteSubscriptionUnsubscribes(t *testing.T) {
	tasks := newTestTaskService(t)
	s := NewMqttSubscriptionWriteService(NewMqttSubscriptionReadService(testSubscriptionRepo{}), NewEcoFlowMqttTask(nil, nil, nil, tasks, nil), testSubscriptionRepo{})
	require.NoError(t, s.Delete(uuid.NewString()))

	require.Equal(t, []string{jobNameEcoFlowMqttUnsubscribe}, jobNames(tasks))
}
