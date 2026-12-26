package compose

import (
	"reflect"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/status"
)

func TestStatusOfChangedService(t *testing.T) {
	project := newWebProject(nil)
	serviceSpec := newWebService(t, project)
	existingNetwork := network.Summary{Network: network.Network{ID: "4f2a", Name: "shop_default"}}

	testCases := map[string]struct {
		containers     []container.Summary
		expectedReport status.Report
	}{
		"no container": {
			containers:     nil,
			expectedReport: status.Report{Status: status.Failed, Message: "missing"},
		},
		"a container of another spec": {
			containers: []container.Summary{
				{
					ID:     "0000000000000000000000000000old0",
					Labels: map[string]string{labels.Service: "web", labels.Hash: "another"},
				},
			},
			expectedReport: status.Report{Status: status.Failed, Message: "a container was not created from this version of the bundle"},
		},
		"a container that lost its network": {
			containers: []container.Summary{
				{
					ID:     "0000000000000000000000000000old0",
					Labels: map[string]string{labels.Service: "web", labels.Hash: serviceSpec.Hash},
				},
			},
			expectedReport: status.Report{Status: status.Failed, Message: "disconnected from network shop_default"},
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			dockerEngine := &fakeDocker{
				containers: testCase.containers,
				networks:   []network.Summary{existingNetwork},
			}
			deployer := newDeployer(dockerEngine, event.Discard)

			report, err := deployer.Status(t.Context(), project)
			if err != nil {
				t.Fatal(err)
			}

			serviceReport := report.Components["web"]
			if !reflect.DeepEqual(serviceReport, testCase.expectedReport) {
				t.Errorf("expected %+v, got %+v", testCase.expectedReport, serviceReport)
			}
		})
	}
}
