package convert_test

import (
	"maps"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/sntns/nemo/next/pkg/installer/compose/convert"
)

func TestConditions(t *testing.T) {
	database := types.ServiceConfig{Name: "database"}
	database.HealthCheck = &types.HealthCheckConfig{Test: []string{"CMD", "true"}}
	// Its healthcheck is that of its image: the compose document has none.
	broker := types.ServiceConfig{Name: "broker"}
	migrate := types.ServiceConfig{Name: "migrate"}
	cache := types.ServiceConfig{Name: "cache"}
	web := types.ServiceConfig{Name: "web"}
	web.DependsOn = types.DependsOnConfig{
		"database": {Condition: types.ServiceConditionStarted},
		"broker":   {Condition: types.ServiceConditionHealthy},
		"migrate":  {Condition: types.ServiceConditionCompletedSuccessfully},
		"cache":    {Condition: types.ServiceConditionStarted},
	}
	worker := types.ServiceConfig{Name: "worker"}
	worker.DependsOn = types.DependsOnConfig{
		"broker":  {Condition: types.ServiceConditionStarted},
		"migrate": {Condition: types.ServiceConditionHealthy},
	}

	conditions := convert.Conditions(&types.Project{
		Services: types.Services{
			"database": database,
			"broker":   broker,
			"migrate":  migrate,
			"cache":    cache,
			"web":      web,
			"worker":   worker,
		},
	})

	expectedConditions := map[string]convert.Condition{
		"database": convert.Healthy,
		"broker":   convert.Healthy,
		"migrate":  convert.Completed,
		"cache":    convert.Running,
		"web":      convert.Running,
		"worker":   convert.Running,
	}
	if !maps.Equal(conditions, expectedConditions) {
		t.Errorf("expected %v, got %v", expectedConditions, conditions)
	}
}
